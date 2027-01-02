package server

import (
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// A connection can stay open for days (SSH, a database, a WebSocket). Its bytes
// must be counted while it runs, not when it closes.
func TestRawJoinCountsWhileOpen(t *testing.T) {
	client, edgeSide := net.Pipe()
	agentSide, app := net.Pipe()
	var up, down atomic.Int64
	done := make(chan struct{})
	go func() {
		defer close(done)
		rawJoin(edgeSide, edgeSide, agentSide, func(in, out int64) {
			up.Add(in)
			down.Add(out)
		})
	}()

	deadline := time.Now().Add(5 * time.Second)
	_ = client.SetDeadline(deadline)
	_ = app.SetDeadline(deadline)

	send := func(from, to net.Conn, msg string) {
		t.Helper()
		go func() { _, _ = from.Write([]byte(msg)) }()
		if _, err := io.ReadFull(to, make([]byte, len(msg))); err != nil {
			t.Fatal(err)
		}
	}
	send(client, app, "question")
	send(app, client, "a longer answer")

	if up.Load() != 8 || down.Load() != 15 {
		t.Fatalf("while open: counted up=%d down=%d, want 8 and 15", up.Load(), down.Load())
	}
	_ = client.Close()
	_ = app.Close()
	<-done
}
