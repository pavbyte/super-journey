package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/ingestra/ingestra/internal/crypto"
	"github.com/ingestra/ingestra/internal/sources"
	"github.com/ingestra/ingestra/internal/storage"
)

type ResolveCredential func(ref string) (kind, value string, err error)

func ProjectCredentials(ctx context.Context, db *storage.DB, box *crypto.Box, projectID string) ResolveCredential {
	return func(ref string) (string, string, error) {
		ct, nonce, _, kind, err := db.GetCredentialSecret(ctx, projectID, ref)
		if err != nil {
			return "", "", fmt.Errorf("credential unavailable")
		}
		plain, err := box.Decrypt(ct, nonce)
		if err != nil {
			return "", "", fmt.Errorf("cannot decrypt credential")
		}
		return kind, string(plain), nil
	}
}

func (resolve ResolveCredential) value(pair sources.KV) (string, error) {
	if pair.CredentialRef == "" {
		return pair.Value, nil
	}
	kind, value, err := resolve(pair.CredentialRef)
	if err != nil {
		return "", err
	}
	if kind == "basic" {
		return "", fmt.Errorf("basic credentials require Basic authentication")
	}
	return value, nil
}

// ApplyHeaderRefs overlays secrets after rendering, so they are never interpreted as templates.
func (resolve ResolveCredential) ApplyHeaderRefs(req *http.Request, headers []sources.KV) error {
	for _, h := range headers {
		if h.CredentialRef == "" {
			continue
		}
		value, err := resolve.value(h)
		if err != nil {
			return err
		}
		req.Header.Set(h.Key, value)
	}
	return nil
}

func (resolve ResolveCredential) ApplyAuth(req *http.Request, auth *sources.AuthRef) error {
	if auth == nil || auth.Kind == "none" || (auth.Kind == "" && auth.CredentialRef == "") {
		return nil
	}
	if auth.CredentialRef == "" {
		return fmt.Errorf("authentication requires a credential")
	}
	kind, value, err := resolve(auth.CredentialRef)
	if err != nil {
		return err
	}
	if auth.Kind != "" && auth.Kind != kind {
		return fmt.Errorf("credential does not match authentication type")
	}
	switch kind {
	case "bearer":
		req.Header.Set("Authorization", "Bearer "+value)
	case "api_key":
		name := auth.HeaderName
		if name == "" {
			name = "X-API-Key"
		}
		req.Header.Set(name, value)
	case "basic":
		var basic struct{ Username, Password string }
		if strings.HasPrefix(strings.TrimSpace(value), "{") {
			if json.Unmarshal([]byte(value), &basic) != nil || basic.Username == "" {
				return fmt.Errorf("invalid basic credential")
			}
		} else {
			var ok bool
			basic.Username, basic.Password, ok = strings.Cut(value, ":")
			if !ok || basic.Username == "" {
				return fmt.Errorf("invalid basic credential")
			}
		}
		req.SetBasicAuth(basic.Username, basic.Password)
	default:
		return fmt.Errorf("unsupported authentication type")
	}
	return nil
}

func NewPollRequest(ctx context.Context, d *sources.Draft, resolve ResolveCredential) (*http.Request, error) {
	if _, err := ValidateURLOrigin(d.URL); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, d.Method, d.URL, bytes.NewReader(d.Body))
	if err != nil {
		return nil, err
	}
	if len(d.Body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, h := range d.Headers {
		if h.CredentialRef == "" {
			req.Header.Set(h.Key, h.Value)
		}
	}
	if err := resolve.ApplyHeaderRefs(req, d.Headers); err != nil {
		return nil, err
	}
	if err := resolve.ApplyAuth(req, d.Auth); err != nil {
		return nil, err
	}
	// Preserve the original URL's escaping and repeated keys.
	var params []string
	for _, pair := range d.Query {
		value, err := resolve.value(pair)
		if err != nil {
			return nil, err
		}
		params = append(params, url.QueryEscape(pair.Key)+"="+url.QueryEscape(value))
	}
	if len(params) > 0 {
		if req.URL.RawQuery != "" {
			req.URL.RawQuery += "&"
		}
		req.URL.RawQuery += strings.Join(params, "&")
	}
	return req, nil
}

// DoPoll keeps query credentials out of execution history and test errors.
func DoPoll(client *http.Client, req *http.Request) (*http.Response, error) {
	resp, err := client.Do(req)
	if e, ok := err.(*url.Error); ok {
		return nil, e.Err
	}
	return resp, err
}
