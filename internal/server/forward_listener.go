package server

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/trqsh-uz/trqsh/pkg/proto"
)

// startForward brings up the TLS 1.3, channel-bound token-authenticated
// inter-edge forwarding listener and advertises this edge's address so peers
// can hand it traffic for tunnels homed here safely even across regions.
func (s *Server) startForward(ctx context.Context) error {
	tlsConf, err := generateForwardServerTLSConfig(s.cfg.InternalToken)
	if err != nil {
		return err
	}
	raw, err := net.Listen("tcp", s.cfg.ForwardAddr)
	if err != nil {
		return fmt.Errorf("server: forward listen %s: %w", s.cfg.ForwardAddr, err)
	}
	tlsConf.NextProtos = []string{forwardPoolALPN} // older peers send no ALPN and stay unpooled
	ln := tls.NewListener(raw, tlsConf)
	s.forwardLn = ln
	s.fwdPool = s.newForwardPoolServer(raw.Addr())

	advertise := s.cfg.ForwardAdvertiseAddr
	if advertise == "" {
		advertise = raw.Addr().String()
	}
	s.fwdAddr = advertise

	// Announce immediately so peers can resolve us without waiting a heartbeat.
	rctx, cancel := context.WithTimeout(ctx, forwardDialTimeout)
	if err := s.reg.RegisterEdge(rctx, s.cfg.EdgeID, advertise, s.edgeTTL()); err != nil {
		s.log.Warn("forward: initial edge register failed", "err", err)
	}
	cancel()

	s.log.Info("forward listener up (tls 1.3)", "addr", raw.Addr().String(), "advertise", advertise)
	s.wg.Add(1)
	go func() { defer s.wg.Done(); s.acceptForward(ctx, ln) }()
	s.wg.Add(1)
	go func() { defer s.wg.Done(); _ = s.fwdPool.srv.Serve(s.fwdPool.ln) }()
	return nil
}

func (s *Server) acceptForward(ctx context.Context, ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			continue
		}
		s.wg.Add(1)
		go func() { defer s.wg.Done(); s.serveForward(c) }()
	}
}

// serveForward handles one inbound TLS 1.3 inter-edge connection: completes
// the TLS handshake, reads the forward header, verifies the channel-bound
// HMAC(InternalToken, EKM) proof in constant time, and serves the route locally.
func (s *Server) serveForward(peer net.Conn) {
	tc, ok := peer.(*tls.Conn)
	if !ok {
		_ = peer.Close()
		return
	}
	hctx, cancel := context.WithTimeout(context.Background(), forwardHandshakeTimeout)
	err := tc.HandshakeContext(hctx)
	cancel()
	if err != nil {
		s.metrics.Errors.WithLabelValues("forward_tls").Inc()
		_ = peer.Close()
		return
	}

	_ = peer.SetReadDeadline(time.Now().Add(forwardHandshakeTimeout))
	hdr, err := proto.ReadStreamInit(peer)
	if err != nil {
		_ = peer.Close()
		return
	}
	_ = peer.SetReadDeadline(time.Time{})

	gotProof := ""
	if hdr.Meta != nil {
		gotProof = hdr.Meta[forwardTokenMeta]
	}
	wantProof, perr := forwardChannelProof(tc.ConnectionState(), s.cfg.InternalToken)
	if perr != nil || s.cfg.InternalToken == "" || subtle.ConstantTimeCompare([]byte(gotProof), []byte(wantProof)) != 1 {
		s.metrics.Errors.WithLabelValues("forward_auth").Inc()
		_ = peer.Close()
		return
	}

	if tc.ConnectionState().NegotiatedProtocol == forwardPoolALPN {
		s.fwdPool.ln.serve(tc) // now owned by the HTTP/2 server
		return
	}

	fc := &forwardedConn{Conn: peer, remote: forwardAddr(hdr.RemoteAddr)}
	switch hdr.Proto {
	case "http", "https":
		// serveHTTPConn owns the conn (and closes it). It reads the replayed request
		// and serves it against the local hub; if the local hub misses (a stale
		// binding) it will NOT re-forward — the single-hop guard there refuses to
		// forward a forwardedConn, so it 404s instead of looping.
		s.metrics.Forwards.WithLabelValues("in").Inc()
		s.serveHTTPConn(fc, hdr.Proto)
	default:
		// Port (tcp/udp) forwarding is intentionally not offered yet — see the note
		// in ingress_tcp.go / ingress_udp.go. Reject anything unexpected.
		s.metrics.Errors.WithLabelValues("forward_proto").Inc()
		_ = peer.Close()
	}
}

const (
	presenceRefreshWorkers = 16
	presenceOpTimeout      = 5 * time.Second
)

// runPresence renews this edge's forwarding address AND every locally-homed route
// binding on the heartbeat cadence, so neither lapses in the shared registry while
// the edge is live. Refreshes run concurrently across a bounded worker pool without
// holding session.bindMu across network I/O, and only explicit lease/ownership
// losses disconnect a live agent (never transient Redis timeouts).
// With HeartbeatInterval==0 (tests) TTLs are infinite, so no refresher is needed.
func (s *Server) runPresence(ctx context.Context) {
	if s.cfg.HeartbeatInterval <= 0 {
		return
	}
	ttl := s.edgeTTL()
	t := time.NewTicker(s.cfg.HeartbeatInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			edgeCtx, edgeCancel := context.WithTimeout(ctx, presenceOpTimeout)
			if err := s.refreshEdgePresence(edgeCtx, ttl); err != nil {
				s.log.Warn("forward: edge address refresh failed", "err", err)
			}
			edgeCancel()

			tunnels := s.hub.snapshotTunnels()
			if len(tunnels) == 0 {
				continue
			}
			workers := presenceRefreshWorkers
			if len(tunnels) < workers {
				workers = len(tunnels)
			}
			jobs := make(chan *boundTunnel, len(tunnels))
			for _, bt := range tunnels {
				jobs <- bt
			}
			close(jobs)

			var wg sync.WaitGroup
			for i := 0; i < workers; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for bt := range jobs {
						if ctx.Err() != nil {
							return
						}
						s.refreshTunnelLease(ctx, bt, ttl)
					}
				}()
			}
			wg.Wait()
		}
	}
}

func (s *Server) refreshTunnelLease(ctx context.Context, bt *boundTunnel, ttl time.Duration) {
	if bt.released.Load() {
		return
	}
	owner := Binding{EdgeID: s.cfg.EdgeID, SessionID: bt.session.sessionID}
	route := Route{Host: bt.host, Proto: s.portRouteProto(protoForType(bt.ttype)), Port: bt.port}

	rctx, cancel := context.WithTimeout(ctx, presenceOpTimeout)
	defer cancel()
	if err := s.reg.AcquireTunnel(rctx, bt.accountID, bt.leaseID, bt.limit, ttl); err != nil {
		if bt.released.Load() {
			return
		}
		s.log.Warn("tunnel lease renewal failed", "tunnel", bt.clientTunnelID, "err", err)
		if errors.Is(err, errTunnelLimit) {
			_ = bt.session.sess.CloseWithError(0, "tunnel lease lost")
		}
		return
	}
	if bt.released.Load() {
		return
	}
	if err := s.reg.Refresh(rctx, route, owner, ttl); err != nil {
		if bt.released.Load() {
			return
		}
		s.log.Warn("route lease renewal failed", "tunnel", bt.clientTunnelID, "err", err)
		if errors.Is(err, errRouteOwned) {
			_ = bt.session.sess.CloseWithError(0, "route lease lost")
		}
	}
}

func (s *Server) refreshEdgePresence(ctx context.Context, ttl time.Duration) error {
	if s.fwdAddr == "" {
		return nil
	}
	return s.reg.RegisterEdge(ctx, s.cfg.EdgeID, s.fwdAddr, ttl)
}
