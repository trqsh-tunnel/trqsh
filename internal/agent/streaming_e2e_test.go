package agent_test

import (
	"compress/gzip"
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/trqsh-uz/trqsh/internal/agent"
	"github.com/trqsh-uz/trqsh/internal/server"
)

// TestStreamedResponsesArriveImmediately proves that a chunk the app has flushed
// reaches the visitor while the app is still working. The app holds back its
// second chunk until the visitor has read the first, so buffering anywhere on
// the way fails the test.
func TestStreamedResponsesArriveImmediately(t *testing.T) {
	const first, second = "data: chunk-1\n\n", "data: chunk-2\n\n"
	gotFirst := make(chan struct{}, 1)
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", r.URL.Query().Get("ct"))
		_, _ = io.WriteString(w, first)
		w.(http.Flusher).Flush()
		select {
		case <-gotFirst:
			_, _ = io.WriteString(w, second)
		case <-time.After(3 * time.Second):
		}
	}))
	defer local.Close()

	edge := startEdgeWithOpts(t, func(cfg *server.Config) { cfg.EnableH2 = true })
	core := newCore(t, edge.AgentAddr().String())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := core.StartTunnel(ctx, agent.TunnelSpec{
		Proto: "http", Addr: strings.TrimPrefix(local.URL, "http://"), Subdomain: "streamed",
	}); err != nil {
		t.Fatalf("StartTunnel: %v", err)
	}

	for _, proto := range []string{"HTTP/1.1", "HTTP/2.0"} {
		for _, ct := range []string{"text/event-stream", "text/html; charset=utf-8", "application/octet-stream"} {
			for _, encoding := range []string{"", "gzip"} {
				t.Run(proto+" "+ct+" "+encoding, func(t *testing.T) {
					var protos http.Protocols
					protos.SetHTTP1(proto == "HTTP/1.1")
					protos.SetHTTP2(proto == "HTTP/2.0")
					tr := &http.Transport{
						Protocols:          &protos,
						DisableCompression: true,
						TLSClientConfig:    &tls.Config{ServerName: "streamed.lvh.me", InsecureSkipVerify: true},
					}
					defer tr.CloseIdleConnections()

					req, _ := http.NewRequest("GET", "https://"+edge.HTTPSAddr().String()+"/", nil)
					req.URL.RawQuery = url.Values{"ct": {ct}}.Encode()
					req.Host = "streamed.lvh.me"
					if encoding != "" {
						req.Header.Set("Accept-Encoding", encoding)
					}
					resp, err := (&http.Client{Transport: tr, Timeout: 8 * time.Second}).Do(req)
					if err != nil {
						t.Fatal(err)
					}
					defer func() { _ = resp.Body.Close() }()
					if resp.Proto != proto {
						t.Fatalf("negotiated %s, want %s", resp.Proto, proto)
					}
					var body io.Reader = resp.Body
					if wantGzip := encoding == "gzip" && strings.HasPrefix(ct, "text/html"); wantGzip != (resp.Header.Get("Content-Encoding") == "gzip") {
						t.Fatalf("Content-Encoding = %q", resp.Header.Get("Content-Encoding"))
					} else if wantGzip {
						if body, err = gzip.NewReader(resp.Body); err != nil {
							t.Fatal(err)
						}
					}
					buf := make([]byte, len(first))
					if _, err := io.ReadFull(body, buf); err != nil || string(buf) != first {
						t.Fatalf("first chunk = %q, err %v", buf, err)
					}
					gotFirst <- struct{}{}
					rest, err := io.ReadAll(body)
					if err != nil || string(rest) != second {
						t.Fatalf("app stopped waiting: the first chunk was held back (rest %q, err %v)", rest, err)
					}
				})
			}
		}
	}
}
