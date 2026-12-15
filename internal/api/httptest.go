package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/ingestra/ingestra/internal/httpclient"
	"github.com/ingestra/ingestra/internal/sources"
	"github.com/ingestra/ingestra/internal/storage"
)

type testResult struct {
	Status     int               `json:"status"`
	DurationMS int64             `json:"duration_ms"`
	Headers    map[string]string `json:"headers"`
	Body       json.RawMessage   `json:"body"`
	Truncated  bool              `json:"truncated"`
	Warning    string            `json:"warning,omitempty"`
}

func (s *Server) resolveProxyConfig(ctx context.Context, projectID string, p *storage.Proxy) (*httpclient.ProxyConfig, error) {
	if p == nil {
		return nil, nil
	}
	if !p.Enabled {
		return nil, fmt.Errorf("proxy disabled")
	}
	pc := &httpclient.ProxyConfig{
		ID:      p.ID,
		Version: p.Version,
		Kind:    p.Kind,
		Host:    p.Host,
		Port:    p.Port,
	}
	if p.CredentialID != nil && *p.CredentialID != "" {
		ct, nonce, _, _, err := s.db.GetCredentialSecret(ctx, projectID, *p.CredentialID)
		if err != nil {
			return nil, fmt.Errorf("proxy credential: %w", err)
		}
		plain, err := s.box.Decrypt(ct, nonce)
		if err != nil {
			return nil, err
		}
		var basic struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if json.Unmarshal(plain, &basic) == nil && basic.Username != "" {
			pc.User, pc.Pass = basic.Username, basic.Password
		} else {
			parts := strings.SplitN(string(plain), ":", 2)
			if len(parts) == 2 {
				pc.User, pc.Pass = parts[0], parts[1]
			}
		}
	}
	return pc, nil
}

func (s *Server) proxyForRef(ctx context.Context, projectID, ref string) (*httpclient.ProxyConfig, error) {
	if ref == "" || ref == "direct" {
		return nil, nil
	}
	p, err := s.db.GetProxy(ctx, projectID, ref)
	if err != nil {
		return nil, fmt.Errorf("proxy %q not found", ref)
	}
	return s.resolveProxyConfig(ctx, projectID, p)
}

func (s *Server) RunHTTPTest(ctx context.Context, projectID string, draft *sources.Draft) (*testResult, error) {
	req, err := httpclient.NewPollRequest(ctx, draft, httpclient.ProjectCredentials(ctx, s.db, s.box, projectID))
	if err != nil {
		return nil, err
	}
	timeout := time.Duration(draft.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	pc, err := s.proxyForRef(ctx, projectID, draft.ProxyRef)
	if err != nil {
		return nil, err
	}
	client, err := s.httpFact.Client(pc, timeout)
	if err != nil {
		return nil, err
	}
	warning := ""
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		warning = "non-read-only method may have side effects"
	}
	start := time.Now()
	resp, err := httpclient.DoPoll(client, req)
	dur := time.Since(start).Milliseconds()
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20+1))
	if err != nil {
		return nil, err
	}
	truncated := len(raw) > 1<<20
	if truncated {
		raw = raw[:1<<20]
	}
	headers := map[string]string{}
	for k, vals := range resp.Header {
		lk := strings.ToLower(k)
		if lk == "authorization" || lk == "cookie" || lk == "set-cookie" {
			headers[k] = "[redacted]"
			continue
		}
		headers[k] = strings.Join(vals, ", ")
	}
	var body json.RawMessage
	if json.Valid(raw) {
		body = prettyJSON(raw)
	} else {
		b, _ := json.Marshal(map[string]string{"raw": string(raw)})
		body = b
	}
	return &testResult{
		Status:     resp.StatusCode,
		DurationMS: dur,
		Headers:    headers,
		Body:       body,
		Truncated:  truncated,
		Warning:    warning,
	}, nil
}

func (s *Server) applyAuth(ctx context.Context, projectID string, a *sources.AuthRef, req *http.Request) error {
	return httpclient.ProjectCredentials(ctx, s.db, s.box, projectID).ApplyAuth(req, a)
}
