package agent

import (
	"bufio"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/trqsh-uz/trqsh/pkg/proto"
)

type pipeStream struct{ net.Conn }

func (pipeStream) ID() uint64 { return 1 }

// TestLegacyFramingStreamsImmediately covers the HTTP/1.1-framed data stream an
// edge without binary framing opens.
func TestLegacyFramingStreamsImmediately(t *testing.T) {
	gotFirst := make(chan struct{})
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "one")
		w.(http.Flusher).Flush()
		select {
		case <-gotFirst:
			_, _ = io.WriteString(w, "two")
		case <-time.After(3 * time.Second):
		}
	}))
	defer local.Close()

	a := New(DefaultConfig(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	edgeSide, agentSide := net.Pipe()
	defer func() { _ = edgeSide.Close() }()
	_ = edgeSide.SetDeadline(time.Now().Add(8 * time.Second))
	go func() {
		a.forwardHTTP(pipeStream{agentSide}, &activeTunnel{spec: TunnelSpec{Proto: "http", Addr: strings.TrimPrefix(local.URL, "http://")}}, &proto.StreamInit{Proto: "http"})
		_ = agentSide.Close()
	}()

	req, _ := http.NewRequest("GET", "http://app.test/", nil)
	if err := req.Write(edgeSide); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(edgeSide), req)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 3)
	if _, err := io.ReadFull(resp.Body, buf); err != nil || string(buf) != "one" {
		t.Fatalf("first chunk = %q, err %v", buf, err)
	}
	close(gotFirst)
	rest, err := io.ReadAll(resp.Body)
	if err != nil || string(rest) != "two" {
		t.Fatalf("first chunk was held back (rest %q, err %v)", rest, err)
	}
}
