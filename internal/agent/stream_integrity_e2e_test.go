package agent_test

import (
	"compress/gzip"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trqsh-uz/trqsh/internal/agent"
	"github.com/trqsh-uz/trqsh/internal/server"
)

// visitor returns a client for one protocol against an edge serving host.
func visitor(t *testing.T, proto, host string) *http.Client {
	t.Helper()
	var protos http.Protocols
	protos.SetHTTP1(proto == "HTTP/1.1")
	protos.SetHTTP2(proto == "HTTP/2.0")
	tr := &http.Transport{
		Protocols:          &protos,
		DisableCompression: true,
		TLSClientConfig:    &tls.Config{ServerName: host, InsecureSkipVerify: true},
	}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr, Timeout: 10 * time.Second}
}

// The agent spreads streams over parallel sessions. The edge used to close the
// extra ones after SessionIdle, since only the primary carries heartbeats, and
// cut whatever they were serving: every download or WebSocket longer than that.
func TestPooledSessionsOutliveTheIdleTimeout(t *testing.T) {
	const chunks = 8
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		for i := range chunks {
			_, _ = fmt.Fprintf(w, "%d", i)
			w.(http.Flusher).Flush()
			time.Sleep(200 * time.Millisecond)
		}
	}))
	defer local.Close()
	edge := startEdgeWithOpts(t, func(cfg *server.Config) {
		cfg.HeartbeatInterval, cfg.SessionIdle = 100*time.Millisecond, 500*time.Millisecond
	})
	cfg := agent.DefaultConfig()
	cfg.Server, cfg.Insecure, cfg.Transport, cfg.APIKey, cfg.HAConnections = edge.AgentAddr().String(), true, "quic", "tq_test", 3
	core := agent.New(cfg, testLogger())
	defer func() { _ = core.Shutdown(context.Background()) }()
	if _, err := core.StartTunnel(context.Background(), agent.TunnelSpec{Proto: "http", Addr: strings.TrimPrefix(local.URL, "http://"), Subdomain: "pooled"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(450 * time.Millisecond) // the extra sessions attach

	var wg sync.WaitGroup
	for i := range 6 {
		wg.Go(func() {
			req, _ := http.NewRequest("GET", "https://"+edge.HTTPSAddr().String()+"/", nil)
			req.Host = "pooled.lvh.me"
			resp, err := visitor(t, "HTTP/1.1", "pooled.lvh.me").Do(req)
			if err != nil {
				t.Errorf("request %d: %v", i, err)
				return
			}
			defer func() { _ = resp.Body.Close() }()
			if b, err := io.ReadAll(resp.Body); err != nil || string(b) != "01234567" {
				t.Errorf("request %d: body %q, %v; want all %d chunks", i, b, err, chunks)
			}
		})
	}
	wg.Wait()
}

// A response the app never finished must reach the visitor as a failure, not as
// a shorter page that looks complete.
func TestBrokenResponseIsNotDeliveredAsComplete(t *testing.T) {
	local := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "half of the page")
		w.(http.Flusher).Flush()
		time.Sleep(100 * time.Millisecond)
		panic(http.ErrAbortHandler)
	}))
	local.Start()
	defer local.Close()
	edge := startEdgeWithOpts(t, func(cfg *server.Config) { cfg.EnableH2 = true })
	core := newCore(t, edge.AgentAddr().String())
	if _, err := core.StartTunnel(context.Background(), agent.TunnelSpec{Proto: "http", Addr: strings.TrimPrefix(local.URL, "http://"), Subdomain: "broken"}); err != nil {
		t.Fatal(err)
	}
	for _, proto := range []string{"HTTP/1.1", "HTTP/2.0"} {
		for _, encoding := range []string{"identity", "gzip"} {
			t.Run(proto+" "+encoding, func(t *testing.T) {
				req, _ := http.NewRequest("GET", "https://"+edge.HTTPSAddr().String()+"/", nil)
				req.Host = "broken.lvh.me"
				req.Header.Set("Accept-Encoding", encoding)
				resp, err := visitor(t, proto, "broken.lvh.me").Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = resp.Body.Close() }()
				var body io.Reader = resp.Body
				if encoding == "gzip" {
					if body, err = gzip.NewReader(resp.Body); err != nil {
						t.Fatal(err)
					}
				}
				b, err := io.ReadAll(body)
				if err == nil {
					t.Fatalf("read %q without an error: the visitor cannot tell it was cut off", b)
				}
				if string(b) != "half of the page" {
					t.Errorf("got %q before the failure, want what the app sent", b)
				}
			})
		}
	}
}
