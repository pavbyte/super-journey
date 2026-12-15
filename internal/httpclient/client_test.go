package httpclient

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestDirectIgnoresProxyEnv(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	os.Setenv("HTTP_PROXY", "http://127.0.0.1:9")
	os.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")
	defer os.Unsetenv("HTTP_PROXY")
	defer os.Unsetenv("HTTPS_PROXY")

	f := NewFactory(true)
	client, err := f.Client(nil, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("direct should ignore HTTP_PROXY env: %v", err)
	}
	resp.Body.Close()
}

func TestValidateURLOrigin(t *testing.T) {
	if _, err := ValidateURLOrigin("https://user:pass@example.com"); err == nil {
		t.Fatal("expected credentials rejection")
	}
	if _, err := ValidateURLOrigin("http://169.254.169.254/"); err == nil {
		t.Fatal("expected metadata rejection")
	}
}
