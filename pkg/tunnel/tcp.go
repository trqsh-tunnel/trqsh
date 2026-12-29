package tunnel

import (
	"context"
	"io"
	"net"
	"time"

	"github.com/hashicorp/yamux"
)

// yamuxConfig builds a yamux config with raised stream windows/backlog,
// keepalive tuned to the given interval, and logging silenced.
func yamuxConfig(keepAlive time.Duration) *yamux.Config {
	c := yamux.DefaultConfig()
	c.LogOutput = io.Discard
	c.MaxStreamWindowSize = yamuxMaxStreamWindow
	c.AcceptBacklog = yamuxAcceptBacklog
	if keepAlive > 0 {
		c.EnableKeepAlive = true
		c.KeepAliveInterval = keepAlive
	}
	return c
}

// yamuxSession adapts a *yamux.Session (over a TLS-TCP conn) to the Session
// interface. yamux has no application error codes, so CloseWithError degrades
// to a plain close; the reason is best-effort only.
type yamuxSession struct {
	sess   *yamux.Session
	ctx    context.Context
	cancel context.CancelFunc
	kind   Kind
}

func newYamuxSession(sess *yamux.Session) *yamuxSession {
	return newYamuxSessionKind(sess, KindTCP)
}

func newYamuxSessionKind(sess *yamux.Session, kind Kind) *yamuxSession {
	ctx, cancel := context.WithCancel(context.Background())
	s := &yamuxSession{sess: sess, ctx: ctx, cancel: cancel, kind: kind}
	// Cancel the session context once the underlying mux closes.
	go func() {
		<-sess.CloseChan()
		cancel()
	}()
	return s
}

func (s *yamuxSession) OpenStream(ctx context.Context) (Stream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ctx.Done() == nil {
		st, err := s.sess.OpenStream()
		if err != nil {
			return nil, err
		}
		return &yamuxStream{Stream: st}, nil
	}
	type openRes struct {
		st  *yamux.Stream
		err error
	}
	ch := make(chan openRes, 1)
	go func() {
		st, err := s.sess.OpenStream()
		ch <- openRes{st: st, err: err}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			return nil, r.err
		}
		return &yamuxStream{Stream: r.st}, nil
	case <-ctx.Done():
		go func() {
			if r := <-ch; r.st != nil {
				_ = r.st.Close()
			}
		}()
		return nil, ctx.Err()
	}
}

func (s *yamuxSession) AcceptStream(ctx context.Context) (Stream, error) {
	st, err := s.sess.AcceptStreamWithContext(ctx)
	if err != nil {
		return nil, err
	}
	return &yamuxStream{Stream: st}, nil
}

func (s *yamuxSession) Kind() Kind               { return s.kind }
func (s *yamuxSession) RemoteAddr() net.Addr     { return s.sess.RemoteAddr() }
func (s *yamuxSession) Context() context.Context { return s.ctx }

func (s *yamuxSession) CloseWithError(code uint32, msg string) error {
	s.cancel()
	return s.sess.Close()
}

// yamuxStream adapts a *yamux.Stream to the Stream interface. yamux.Stream
// already satisfies net.Conn; we only add ID().
type yamuxStream struct {
	*yamux.Stream
}

func (s *yamuxStream) ID() uint64 { return uint64(s.StreamID()) }
