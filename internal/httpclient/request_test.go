package httpclient

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ingestra/ingestra/internal/sources"
)

func testCredential(ref string) (string, string, error) {
	switch ref {
	case "login":
		return "basic", `{"username":"alice","password":"a:b"}`, nil
	case "legacy":
		return "basic", "alice:a:b", nil
	case "token":
		return "bearer", "test-token", nil
	case "key":
		return "api_key", "a+b &c", nil
	case "custom":
		return "header", "{{event.name}}", nil
	default:
		return "", "", errors.New("missing credential")
	}
}

func TestPollRequest(t *testing.T) {
	for _, ref := range []string{"login", "legacy"} {
		d := sources.Draft{
			Method: "POST", URL: "https://example.org/path?k=1%202",
			Query: []sources.KV{
				{Key: "k", Value: "other"},
				{Key: "api key", CredentialRef: "key"},
			},
			Headers: []sources.KV{
				{Key: "Content-Type", Value: "application/vnd.test+json"},
				{Key: "X-Token", Value: "ignored", CredentialRef: "token"},
			},
			Auth: &sources.AuthRef{Kind: "basic", CredentialRef: ref},
			Body: []byte(`{"n":42}`),
		}
		req, err := NewPollRequest(context.Background(), &d, testCredential)
		if err != nil {
			t.Fatal(err)
		}
		if user, pass, ok := req.BasicAuth(); !ok || user != "alice" || pass != "a:b" {
			t.Errorf("incorrect Basic authentication for %s", ref)
		}
		if req.URL.RawQuery != "k=1%202&k=other&api+key=a%2Bb+%26c" {
			t.Error("incorrect query encoding or order")
		}
		if req.Header.Get("X-Token") != "test-token" || req.Header.Get("Content-Type") != "application/vnd.test+json" {
			t.Error("incorrect headers")
		}
		body, err := io.ReadAll(req.Body)
		if err != nil || string(body) != string(d.Body) || req.Method != "POST" {
			t.Error("incorrect request method or body")
		}
	}
}

func TestRenderedHeaderRefsAndAuth(t *testing.T) {
	resolve := ResolveCredential(testCredential)
	req := &http.Request{Header: http.Header{"X-Event": {"rendered"}}}
	headers := []sources.KV{{Key: "X-Event", Value: "{{event.name}}"}, {Key: "X-Key", CredentialRef: "custom"}}
	if err := resolve.ApplyHeaderRefs(req, headers); err != nil {
		t.Fatal(err)
	}
	if req.Header.Get("X-Event") != "rendered" || req.Header.Get("X-Key") != "{{event.name}}" {
		t.Error("expected rendered literal and unmodified credential")
	}
	for _, tc := range []struct{ ref, name, expected string }{
		{"token", "Authorization", "Bearer test-token"},
		{"key", "X-API-Key", "a+b &c"},
	} {
		if err := resolve.ApplyAuth(req, &sources.AuthRef{CredentialRef: tc.ref}); err != nil || req.Header.Get(tc.name) != tc.expected {
			t.Errorf("incorrect inferred auth for %s", tc.ref)
		}
	}
}

func TestInvalidCredentialsStopPoll(t *testing.T) {
	for _, d := range []sources.Draft{
		{Headers: []sources.KV{{Key: "X-Key", CredentialRef: "missing"}}},
		{Query: []sources.KV{{Key: "key", CredentialRef: "missing"}}},
		{Query: []sources.KV{{Key: "key", CredentialRef: "login"}}},
		{Auth: &sources.AuthRef{Kind: "basic", CredentialRef: "token"}},
		{Auth: &sources.AuthRef{Kind: "basic"}},
	} {
		d.URL = "https://example.org"
		if req, err := NewPollRequest(context.Background(), &d, testCredential); req != nil || err == nil {
			t.Error("expected request construction to fail")
		}
	}
}

func TestPollErrorOmitsQuery(t *testing.T) {
	d := sources.Draft{URL: "https://example.org", Query: []sources.KV{{Key: "token", CredentialRef: "token"}}}
	req, err := NewPollRequest(context.Background(), &d, testCredential)
	if err != nil {
		t.Fatal(err)
	}
	req.URL.Scheme = "invalid" // Force a local transport error without network access.
	if _, err := DoPoll(http.DefaultClient, req); err == nil || strings.Contains(err.Error(), "test-token") {
		t.Error("expected a sanitized transport error")
	}
}
