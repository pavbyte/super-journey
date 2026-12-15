package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
)

// Synthetic upstreams for Scenario A:
// - alerts API (state machine)
// - HTTP forward proxy with capture
// - incident API
// - notification API (can fail N times)

func main() {
	alertsAddr := flag.String("alerts", ":18080", "alerts listen")
	incidentAddr := flag.String("incident", ":18081", "incident listen")
	notifyAddr := flag.String("notify", ":18082", "notify listen")
	proxyAddr := flag.String("proxy", ":18888", "http proxy listen")
	flag.Parse()

	var state atomic.Value
	state.Store("normal")
	var notifyFailsLeft atomic.Int64

	muxAlerts := http.NewServeMux()
	muxAlerts.HandleFunc("/alerts", func(w http.ResponseWriter, r *http.Request) {
		st := state.Load().(string)
		payload := map[string]any{
			"status": "success",
			"data": map[string]any{
				"alerts": []map[string]any{
					{"id": "A-101", "state": st, "labels": map[string]string{"service": "payments", "severity": "critical"}, "value": "95.2"},
					{"id": "A-102", "state": "normal", "labels": map[string]string{"service": "orders", "severity": "warning"}, "value": "75.0"},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(payload)
	})
	muxAlerts.HandleFunc("/control/state", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			State string `json:"state"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.State != "" {
			state.Store(body.State)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"state": state.Load()})
	})

	var incidents []map[string]any
	var notifications []map[string]any
	var mu sync.Mutex

	muxIncident := http.NewServeMux()
	muxIncident.HandleFunc("/api/incidents", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		item := map[string]any{"body": json.RawMessage(b), "idempotency": r.Header.Get("Idempotency-Key")}
		mu.Lock()
		incidents = append(incidents, item)
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "created"})
	})
	muxIncident.HandleFunc("/_capture", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_ = json.NewEncoder(w).Encode(incidents)
	})

	muxNotify := http.NewServeMux()
	muxNotify.HandleFunc("/api/send", func(w http.ResponseWriter, r *http.Request) {
		if notifyFailsLeft.Add(-1) >= 0 {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		notifications = append(notifications, map[string]any{"body": json.RawMessage(b)})
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "sent"})
	})
	muxNotify.HandleFunc("/control/fail", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Count int64 `json:"count"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		notifyFailsLeft.Store(body.Count)
		_ = json.NewEncoder(w).Encode(map[string]any{"fail_next": body.Count})
	})
	muxNotify.HandleFunc("/_capture", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_ = json.NewEncoder(w).Encode(notifications)
	})

	var proxied []map[string]any
	proxyHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			http.Error(w, "CONNECT not implemented in mock", http.StatusNotImplemented)
			return
		}
		mu.Lock()
		proxied = append(proxied, map[string]any{"method": r.Method, "url": r.URL.String(), "host": r.Host})
		mu.Unlock()
		outReq, err := http.NewRequestWithContext(r.Context(), r.Method, r.URL.String(), r.Body)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		outReq.Header = r.Header.Clone()
		resp, err := http.DefaultTransport.RoundTrip(outReq)
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		defer resp.Body.Close()
		for k, vv := range resp.Header {
			for _, v := range vv {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})
	muxProxy := http.NewServeMux()
	muxProxy.HandleFunc("/_capture", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_ = json.NewEncoder(w).Encode(proxied)
	})
	muxProxy.HandleFunc("/", proxyHandler.ServeHTTP)

	go func() { log.Fatal(http.ListenAndServe(*alertsAddr, muxAlerts)) }()
	go func() { log.Fatal(http.ListenAndServe(*incidentAddr, muxIncident)) }()
	go func() { log.Fatal(http.ListenAndServe(*notifyAddr, muxNotify)) }()
	fmt.Fprintf(os.Stdout, "mocks ready alerts=%s incident=%s notify=%s proxy=%s\n", *alertsAddr, *incidentAddr, *notifyAddr, *proxyAddr)
	log.Fatal(http.ListenAndServe(*proxyAddr, muxProxy))
}
