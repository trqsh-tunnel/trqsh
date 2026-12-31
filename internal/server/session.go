package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/trqsh-uz/trqsh/pkg/proto"
	"github.com/trqsh-uz/trqsh/pkg/tunnel"
)

const protocolVersion = "1"

// serveSession runs the full lifecycle of one agent session: control-stream
// handshake, authentication, then the control loop until the session dies.
func (s *Server) serveSession(ctx context.Context, sess tunnel.Session) {
	closeReason := "session closed"
	defer func() { _ = sess.CloseWithError(0, closeReason) }()

	// The agent opens the control stream first.
	hsCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	control, err := sess.AcceptStream(hsCtx)
	cancel()
	if err != nil {
		s.log.Warn("no control stream", "err", err)
		return
	}

	hello, err := readHello(control)
	if err != nil {
		s.metrics.Errors.WithLabelValues("hello").Inc()
		return
	}
	if hello.ProtocolVersion != "" && hello.ProtocolVersion != protocolVersion {
		closeReason = rejectSession(control, proto.CodeVersionUnsupported, "unsupported protocol version")
		return
	}

	// Client-kind policy (plan/00 §1, plan/13 Phase 3): explicit non-desktop
	// kinds are the retired standalone CLI and are refused. Empty kind is a
	// legacy pre-kind agent (old CLI *and* old desktop builds) — accepted for
	// grace during the transition, logged so its retirement can be tracked.
	if hello.ClientKind != "" && hello.ClientKind != "desktop" {
		s.metrics.Errors.WithLabelValues("client_retired").Inc()
		s.log.Info("agent client kind refused", "kind", hello.ClientKind, "agent_version", hello.AgentVersion)
		closeReason = rejectSession(control, proto.CodeClientRetired, "standalone CLI is retired — use the trqsh desktop app: https://trqsh.uz/download")
		return
	}
	if hello.ClientKind == "" {
		s.log.Debug("legacy agent without client_kind accepted (grace)", "agent_version", hello.AgentVersion)
	}

	accountID, plan, err := s.ent.Authenticate(ctx, hello.ApiKey)
	if err != nil {
		code := proto.CodeAuthInvalid
		if hello.ApiKey == "" {
			code = proto.CodeAuthRequired
		}
		s.metrics.Errors.WithLabelValues("auth_failed").Inc()
		s.log.Info("agent auth failed", "code", code, "agent_version", hello.AgentVersion)
		closeReason = rejectSession(control, code, "authentication failed")
		return
	}

	// Optional HA data-only pool attachment: when an agent opens extra parallel
	// QUIC sessions advertising "pool:<primarySessionID>", attach them to the
	// existing primary session owned by the same account so outbound data streams
	// spread across multiple independent congestion windows without duplicating
	// tunnel registrations or quota counts.
	for _, feat := range hello.Features {
		if targetID, ok := strings.CutPrefix(feat, "pool:"); ok && targetID != "" {
			s.servePoolSession(ctx, sess, control, targetID, accountID, plan)
			return
		}
	}

	a := &agentSession{
		sess:               sess,
		control:            control,
		sessionID:          newSessionID(),
		accountID:          accountID,
		plan:               plan,
		apiKey:             hello.ApiKey,
		tunnels:            make(map[string]*boundTunnel),
		supportsBinaryHTTP: slices.Contains(hello.Features, proto.FeatureBinaryHTTP),
	}
	if ds, ok := sess.(tunnel.DatagramSession); ok && slices.Contains(hello.Features, "udp-dgram") {
		a.dgramSess = ds
	}

	if err := a.writeControl(&proto.Envelope{Msg: &proto.Envelope_AuthResp{AuthResp: &proto.AuthResp{
		Ok:        true,
		AccountId: accountID,
		Plan:      plan,
		SessionId: a.sessionID,
	}}}); err != nil {
		return
	}

	s.hub.addSession(a)
	s.metrics.SessionsActive.Inc()
	s.log.Info("agent session up", "session", a.sessionID, "account", accountID, "plan", plan, "kind", sess.Kind(), "client_kind", hello.ClientKind, "agent_version", hello.AgentVersion)

	defer func() {
		s.teardownSession(ctx, a)
		s.metrics.SessionsActive.Dec()
		s.log.Info("agent session down", "session", a.sessionID)
	}()

	// Heartbeat: periodically ping the agent; a write failure means it's gone.
	hbCtx, hbCancel := context.WithCancel(ctx)
	defer hbCancel()
	go s.heartbeat(hbCtx, a)
	if a.dgramSess != nil {
		go s.serveDatagrams(hbCtx, a)
	}

	s.controlLoop(ctx, a)
}

func (s *Server) controlLoop(ctx context.Context, a *agentSession) {
	for {
		if s.cfg.SessionIdle > 0 {
			_ = a.control.SetReadDeadline(time.Now().Add(s.cfg.SessionIdle))
		}
		env, err := proto.ReadMsg(a.control)
		if err != nil {
			if !errors.Is(err, io.EOF) && ctx.Err() == nil {
				s.log.Debug("control read ended", "session", a.sessionID, "err", err)
			}
			return
		}
		switch env.GetMsg().(type) {
		case *proto.Envelope_Bind:
			resp := s.handleBind(ctx, a, env.GetBind())
			if err := a.writeControl(&proto.Envelope{Msg: &proto.Envelope_BindResp{BindResp: resp}}); err != nil {
				return
			}
			if resp.Ok {
				s.log.Info("tunnel bound", "session", a.sessionID, "url", resp.PublicUrl)
			}
		case *proto.Envelope_Unbind:
			s.handleUnbind(ctx, a, env.GetUnbind().ClientTunnelId)
		case *proto.Envelope_Ping:
			_ = a.writeControl(&proto.Envelope{Msg: &proto.Envelope_Pong{Pong: &proto.Pong{
				TsUnixMs: env.GetPing().TsUnixMs,
			}}})
		case *proto.Envelope_Pong:
			// liveness ack — deadline already refreshed by the read
		default:
			// ignore unexpected control messages
		}
	}
}

func (s *Server) heartbeat(ctx context.Context, a *agentSession) {
	if s.cfg.HeartbeatInterval <= 0 {
		return
	}
	t := time.NewTicker(s.cfg.HeartbeatInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := a.writeControl(&proto.Envelope{Msg: &proto.Envelope_Ping{Ping: &proto.Ping{
				TsUnixMs: time.Now().UnixMilli(),
			}}}); err != nil {
				_ = a.sess.CloseWithError(0, "heartbeat failed")
				return
			}
		}
	}
}

// teardownSession removes a dead session and releases all its tunnels.
func (s *Server) teardownSession(ctx context.Context, a *agentSession) {
	a.bindMu.Lock()
	defer a.bindMu.Unlock()
	a.mu.Lock()
	a.closed = true
	tunnels := make([]*boundTunnel, 0, len(a.tunnels))
	for _, bt := range a.tunnels {
		tunnels = append(tunnels, bt)
	}
	a.tunnels = make(map[string]*boundTunnel)
	a.mu.Unlock()

	a.closePoolSessions()
	for _, bt := range tunnels {
		s.releaseTunnel(ctx, bt)
	}
	s.hub.removeSession(a)
}

func (s *Server) servePoolSession(ctx context.Context, sess tunnel.Session, control tunnel.Stream, targetID, accountID, plan string) {
	primary := s.hub.LookupSession(targetID)
	if primary == nil || primary.accountID != accountID {
		_ = rejectSession(control, proto.CodeAuthInvalid, "unknown primary session for pool")
		return
	}
	if err := proto.WriteMsg(control, &proto.Envelope{Msg: &proto.Envelope_AuthResp{AuthResp: &proto.AuthResp{
		Ok:        true,
		AccountId: accountID,
		Plan:      plan,
		SessionId: targetID,
	}}}); err != nil {
		return
	}
	primary.attachPoolSession(sess)
	defer primary.detachPoolSession(sess)
	s.log.Debug("agent pool session attached", "primary", targetID, "kind", sess.Kind())

	// Keep the pool session until it dies or the primary drops. There is no idle
	// deadline: agents send nothing here, so one would cut the streams in flight
	// every SessionIdle. The transport's own keepalive detects a dead peer.
	for {
		env, err := proto.ReadMsg(control)
		if err != nil {
			return
		}
		if p := env.GetPing(); p != nil {
			_ = proto.WriteMsg(control, &proto.Envelope{Msg: &proto.Envelope_Pong{Pong: &proto.Pong{
				TsUnixMs: p.TsUnixMs,
			}}})
		}
	}
}

func readHello(r tunnel.Stream) (*proto.Hello, error) {
	_ = r.SetReadDeadline(time.Now().Add(10 * time.Second))
	env, err := proto.ReadMsg(r)
	_ = r.SetReadDeadline(time.Time{})
	if err != nil {
		return nil, err
	}
	hello := env.GetHello()
	if hello == nil {
		return nil, errors.New("server: first control message was not Hello")
	}
	return hello, nil
}

// rejectSession answers a failed handshake and lingers until the agent hangs up
// (at most 2s): closing a QUIC connection at once discards unsent stream data,
// leaving the agent with only "session closed" instead of the reason. The
// returned close reason carries the code for agents that still miss the reply.
func rejectSession(control tunnel.Stream, code, msg string) string {
	writeAuthErr(control, code, msg)
	_ = control.Close()
	_ = control.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, _ = io.Copy(io.Discard, control)
	return code + ": " + msg
}

func writeAuthErr(w io.Writer, code, msg string) {
	_ = proto.WriteMsg(w, &proto.Envelope{Msg: &proto.Envelope_AuthResp{AuthResp: &proto.AuthResp{
		Ok:    false,
		Error: proto.NewError(code, msg),
	}}})
}

func newSessionID() string {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	return "sess_" + hex.EncodeToString(buf)
}
