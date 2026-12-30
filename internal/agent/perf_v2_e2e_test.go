package agent_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trqsh-uz/trqsh/internal/agent"
	"github.com/trqsh-uz/trqsh/internal/server"
)

func TestBinaryHTTPCompressionAndHAPool(t *testing.T) {
	t.Setenv("TRQSH_CLIENT_KIND", "desktop")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Local upstream serving:
	// - /big-js: 16 KiB uncompressed JS (should be gzip-compressed by agent when Accept-Encoding: gzip)
	// - /echo: echoes POST body back verbatim
	// - /empty: 204 No Content
	bigPayload := strings.Repeat("export const chunk = 'hello-trqsh-binary-http';\n", 400)
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/big-js":
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = io.WriteString(w, bigPayload)
		case "/echo":
			body, _ := io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("X-Echo-Method", r.Method)
			_, _ = w.Write(body)
		case "/empty":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer local.Close()

	// Spin up an in-process edge server (QUIC + HTTP + HTTPS/H2).
	scfg := server.DefaultConfig()
	scfg.BaseDomain = "example.test"
	scfg.PublicHost = "eu.edge.example.test"
	scfg.QUICAddr = "127.0.0.1:0"
	scfg.TCPAddr = "127.0.0.1:0"
	scfg.HTTPAddr = "127.0.0.1:0"
	scfg.HTTPSAddr = "127.0.0.1:0"
	scfg.MetricsAddr = ""
	scfg.EnableH2 = true
	srv, err := server.New(scfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	go func() { _ = srv.Run(ctx) }()
	<-srv.Ready()

	// Start an agent with HA pool (3 total sessions: 1 primary + 2 pooled).
	acfg := agent.DefaultConfig()
	acfg.Server = srv.AgentAddr().String()
	acfg.Insecure = true
	acfg.HAConnections = 3
	a := agent.New(acfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer func() { _ = a.Shutdown(context.Background()) }()

	tun, err := a.StartTunnel(ctx, agent.TunnelSpec{
		Name:      "perf-v2",
		Proto:     "http",
		Addr:      strings.TrimPrefix(local.URL, "http://"),
		Subdomain: "perfv2",
	})
	if err != nil {
		t.Fatalf("StartTunnel: %v", err)
	}
	host := strings.TrimPrefix(tun.PublicURL, "https://")
	host = strings.TrimPrefix(host, "http://")

	// Wait briefly for the 2 staggered HA pool sessions to attach.
	time.Sleep(450 * time.Millisecond)

	// Disable automatic decompression on http.Client so we can inspect
	// Content-Encoding: gzip directly.
	client := &http.Client{
		Transport: &http.Transport{DisableCompression: true},
		Timeout:   5 * time.Second,
	}
	edgeBase := "http://" + srv.HTTPAddr().String()

	// 1. Uncompressed JS should be gzip-compressed by the agent when requested.
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, edgeBase+"/big-js", nil)
	req.Host = host
	req.Header.Set("Accept-Encoding", "gzip, br")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET /big-js: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /big-js status=%d", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("expected agent-side gzip Content-Encoding, got %q", got)
	}
	gr, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	decompressed, err := io.ReadAll(gr)
	_ = gr.Close()
	_ = resp.Body.Close()
	if err != nil || string(decompressed) != bigPayload {
		t.Fatalf("decompressed payload mismatch: err=%v len=%d want=%d", err, len(decompressed), len(bigPayload))
	}

	// 2. POST body round-trip over binary HTTP framing.
	postBody := bytes.Repeat([]byte("trqsh-post-payload-"), 128)
	preq, _ := http.NewRequestWithContext(ctx, http.MethodPost, edgeBase+"/echo", bytes.NewReader(postBody))
	preq.Host = host
	presp, err := client.Do(preq)
	if err != nil {
		t.Fatalf("POST /echo: %v", err)
	}
	gotBody, _ := io.ReadAll(presp.Body)
	_ = presp.Body.Close()
	if presp.StatusCode != http.StatusOK || !bytes.Equal(gotBody, postBody) {
		t.Fatalf("POST /echo mismatch: status=%d len=%d want=%d", presp.StatusCode, len(gotBody), len(postBody))
	}

	// 3. 204 No Content and HEAD should complete cleanly with keep-alive intact.
	for _, tc := range []struct {
		method string
		path   string
		status int
	}{
		{http.MethodGet, "/empty", http.StatusNoContent},
		{http.MethodHead, "/big-js", http.StatusOK},
	} {
		r, _ := http.NewRequestWithContext(ctx, tc.method, edgeBase+tc.path, nil)
		r.Host = host
		res, err := client.Do(r)
		if err != nil {
			t.Fatalf("%s %s: %v", tc.method, tc.path, err)
		}
		b, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != tc.status || len(b) != 0 {
			t.Fatalf("%s %s: got status=%d bodyLen=%d, want status=%d bodyLen=0", tc.method, tc.path, res.StatusCode, len(b), tc.status)
		}
	}

	// 4. Fan out 24 concurrent requests across the 3-session HA QUIC pool.
	var wg sync.WaitGroup
	errCh := make(chan error, 24)
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, _ := http.NewRequestWithContext(ctx, http.MethodGet, edgeBase+"/big-js", nil)
			r.Host = host
			r.Header.Set("Accept-Encoding", "gzip")
			res, err := client.Do(r)
			if err != nil {
				errCh <- err
				return
			}
			_, _ = io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
			if res.StatusCode != http.StatusOK {
				errCh <- io.ErrUnexpectedEOF
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent HA pool request failed: %v", err)
	}
}
