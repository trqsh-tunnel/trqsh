package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestResolveEdgeServer(t *testing.T) {
	var hits atomic.Int64
	geoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/geo" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"region": map[string]string{
				"code":     "eu",
				"endpoint": "eu.edge.trqsh.uz:4443",
			},
			"regions": []map[string]string{
				{"code": "eu", "endpoint": "eu.edge.trqsh.uz:4443"},
				{"code": "us", "endpoint": "us.edge.trqsh.uz:4443"},
				{"code": "ap", "endpoint": "ap.edge.trqsh.uz:4443"},
			},
		})
	}))
	defer geoSrv.Close()

	origProbe := probeEndpointFunc
	t.Cleanup(func() { probeEndpointFunc = origProbe })

	// 1. Auto races all regional endpoints and picks the lowest-latency PoP
	// even when /v1/geo defaulted to a different region ("eu").
	probeEndpointFunc = func(ctx context.Context, addr string) error {
		delays := map[string]time.Duration{
			"ap.edge.trqsh.uz:4443": 5 * time.Millisecond,
			"eu.edge.trqsh.uz:4443": 120 * time.Millisecond,
			"us.edge.trqsh.uz:4443": 200 * time.Millisecond,
		}
		timer := time.NewTimer(delays[addr])
		defer timer.Stop()
		select {
		case <-timer.C:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	cfg := DefaultConfig()
	cfg.APIBase = geoSrv.URL
	cfg.Region = "auto"
	if got := resolveEdgeServer(context.Background(), cfg); got != "ap.edge.trqsh.uz:4443" {
		t.Fatalf("auto region lowest RTT: got %q, want ap.edge.trqsh.uz:4443", got)
	}

	// 2. If all TCP probes fail, auto falls back to /v1/geo's default region.endpoint.
	probeEndpointFunc = func(_ context.Context, _ string) error {
		return errors.New("tcp blocked")
	}
	if got := resolveEdgeServer(context.Background(), cfg); got != "eu.edge.trqsh.uz:4443" {
		t.Fatalf("auto region probe fallback: got %q, want eu.edge.trqsh.uz:4443", got)
	}

	// 3. Explicit region picks matching region from regions list (case-insensitive) without probing.
	cfg.Region = "US"
	if got := resolveEdgeServer(context.Background(), cfg); got != "us.edge.trqsh.uz:4443" {
		t.Fatalf("explicit US region: got %q, want us.edge.trqsh.uz:4443", got)
	}

	// 4. Unknown explicit region falls back to DefaultServer.
	cfg.Region = "mars"
	if got := resolveEdgeServer(context.Background(), cfg); got != DefaultServer {
		t.Fatalf("unknown region: got %q, want %q", got, DefaultServer)
	}

	// 5. Custom Server bypasses /v1/geo completely.
	before := hits.Load()
	custom := DefaultConfig()
	custom.Server = "127.0.0.1:14443"
	custom.APIBase = geoSrv.URL
	if got := resolveEdgeServer(context.Background(), custom); got != "127.0.0.1:14443" {
		t.Fatalf("custom server: got %q, want 127.0.0.1:14443", got)
	}
	if hits.Load() != before {
		t.Fatalf("custom server should not query /v1/geo (hits increased from %d to %d)", before, hits.Load())
	}

	// 6. /v1/geo HTTP error falls back to DefaultServer cleanly.
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer errSrv.Close()
	cfg.APIBase = errSrv.URL
	cfg.Region = "auto"
	if got := resolveEdgeServer(context.Background(), cfg); got != DefaultServer {
		t.Fatalf("geo 500 fallback: got %q, want %q", got, DefaultServer)
	}
}

func TestSelectFastestEndpointRealTCP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	// Obtain a closed port so one candidate immediately fails while the live listener wins.
	deadLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen dead: %v", err)
	}
	deadAddr := deadLn.Addr().String()
	_ = deadLn.Close()

	got := selectFastestEndpoint(context.Background(), []string{deadAddr, ln.Addr().String()})
	if got != ln.Addr().String() {
		t.Fatalf("expected healthy listener %q, got %q", ln.Addr().String(), got)
	}
}

func TestLocalAPIConfigRoundTrip(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "trqsh.yml")
	t.Setenv("TRQSH_CONFIG", cfgPath)

	cfg := DefaultConfig()
	cfg.Server = "127.0.0.1:14443"
	a := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer func() { _ = a.Shutdown(context.Background()) }()

	// Populate local TLS transports first so we can verify UpdateRuntimeConfig clears them.
	_ = a.localTLSTransport()
	_ = a.localH2Transport()

	api := NewLocalAPI(a)
	h := api.Handler()

	// GET /config returns defaults.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /config: status %d", rec.Code)
	}
	var got RuntimeConfig
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode GET /config: %v", err)
	}
	if got.Region != "auto" || got.LocalTLSInsecure {
		t.Fatalf("unexpected default RuntimeConfig: %+v", got)
	}

	// POST /config updates region and local_tls_insecure, persists to TRQSH_CONFIG, and resets TLS transports.
	body := bytes.NewBufferString(`{"region":" US ","local_tls_insecure":true}`)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/config", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /config: status %d body=%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode POST /config: %v", err)
	}
	if got.Region != "us" || !got.LocalTLSInsecure {
		t.Fatalf("unexpected updated RuntimeConfig: %+v", got)
	}

	// Cached TLS transports should have been invalidated by toggling local_tls_insecure.
	a.localTLSMu.Lock()
	cleared := a.localTLSRT == nil && a.localH2RT == nil
	a.localTLSMu.Unlock()
	if !cleared {
		t.Fatal("expected cached localTLSRT and localH2RT to be reset when local_tls_insecure changes")
	}

	// Persisted config on disk matches updated settings.
	reloaded, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load persisted config: %v", err)
	}
	if reloaded.Region != "us" || !reloaded.LocalTLSInsecure {
		t.Fatalf("persisted config mismatch: region=%q local_tls_insecure=%v", reloaded.Region, reloaded.LocalTLSInsecure)
	}

	// Invalid JSON returns 400.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/config", bytes.NewBufferString("{bad")))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad JSON POST /config: got %d, want 400", rec.Code)
	}
}
