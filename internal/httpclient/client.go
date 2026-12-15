package httpclient

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// ProxyConfig describes a named outbound proxy. Nil ProxyURL means direct (Proxy: nil).
type ProxyConfig struct {
	ID      string
	Version int
	Kind    string // http, https, socks5
	Host    string
	Port    int
	User    string
	Pass    string
}

type Factory struct {
	mu        sync.Mutex
	transports map[string]*http.Transport
	allowPrivate bool
}

func NewFactory(allowPrivate bool) *Factory {
	return &Factory{
		transports:   make(map[string]*http.Transport),
		allowPrivate: allowPrivate,
	}
}

func (f *Factory) Client(proxy *ProxyConfig, timeout time.Duration) (*http.Client, error) {
	tr, err := f.transport(proxy)
	if err != nil {
		return nil, err
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse // no redirects by default
		},
	}, nil
}

func (f *Factory) transport(proxy *ProxyConfig) (*http.Transport, error) {
	key := "direct"
	if proxy != nil {
		key = fmt.Sprintf("%s:v%d", proxy.ID, proxy.Version)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if t, ok := f.transports[key]; ok {
		return t, nil
	}
	tr := &http.Transport{
		Proxy:                 nil, // never use HTTP_PROXY env
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
	}
	if proxy != nil {
		u := &url.URL{
			Scheme: proxy.Kind,
			Host:   fmt.Sprintf("%s:%d", proxy.Host, proxy.Port),
		}
		if proxy.Kind == "https" {
			u.Scheme = "http" // CONNECT via HTTP proxy URL scheme
		}
		if proxy.User != "" {
			u.User = url.UserPassword(proxy.User, proxy.Pass)
		}
		proxyURL := u
		tr.Proxy = http.ProxyURL(proxyURL)
		tr.DialContext = (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	} else {
		// Direct: validate resolved IPs to prevent DNS rebinding to metadata/link-local.
		tr.DialContext = f.safeDial
	}
	f.transports[key] = tr
	return tr, nil
}

func (f *Factory) Invalidate(proxyID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, t := range f.transports {
		if strings.HasPrefix(k, proxyID+":") {
			t.CloseIdleConnections()
			delete(f.transports, k)
		}
	}
}

func (f *Factory) safeDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	var last error
	for _, ipa := range ips {
		if err := f.validateIP(ipa.IP); err != nil {
			last = err
			continue
		}
		d := net.Dialer{Timeout: 10 * time.Second}
		c, err := d.DialContext(ctx, network, net.JoinHostPort(ipa.IP.String(), port))
		if err != nil {
			last = err
			continue
		}
		return c, nil
	}
	if last == nil {
		last = fmt.Errorf("no usable addresses for %s", host)
	}
	return nil, last
}

func (f *Factory) validateIP(ip net.IP) error {
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		if !f.allowPrivate {
			return fmt.Errorf("blocked address: %s", ip)
		}
	}
	if ip4 := ip.To4(); ip4 != nil {
		// cloud metadata
		if ip4[0] == 169 && ip4[1] == 254 {
			return fmt.Errorf("blocked link-local/metadata address: %s", ip)
		}
		if !f.allowPrivate {
			if ip4[0] == 10 ||
				(ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31) ||
				(ip4[0] == 192 && ip4[1] == 168) {
				return fmt.Errorf("blocked private address: %s", ip)
			}
		}
	}
	return nil
}

// ValidateURLOrigin ensures http/https and rejects credentials in URL.
func ValidateURLOrigin(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	if u.User != nil {
		return nil, fmt.Errorf("credentials in URL are not allowed")
	}
	if u.Host == "" {
		return nil, fmt.Errorf("missing host")
	}
	host := strings.ToLower(u.Hostname())
	if host == "metadata.google.internal" || host == "169.254.169.254" {
		return nil, fmt.Errorf("prohibited origin")
	}
	return u, nil
}

func ReadLimited(r io.Reader, max int64) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, max+1))
}
