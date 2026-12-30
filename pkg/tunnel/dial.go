package tunnel

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/yamux"
	quic "github.com/quic-go/quic-go"
)

// Dialer establishes a multiplexed Session to an edge. By default it prefers
// QUIC and races TCP+yamux after a short Happy Eyeballs head start so blocked
// UDP networks connect in ~250ms instead of waiting out the full dial timeout.
type Dialer struct {
	// TLSConfig is used for both QUIC and TLS-over-TCP. ALPN is forced to the
	// trqsh protocol token if the caller left NextProtos empty.
	TLSConfig *tls.Config
	// Prefer selects the primary transport. Zero value means KindQUIC.
	Prefer Kind
	// ForceKind pins a single transport and disables fallback when set.
	ForceKind Kind
	// DialTimeout bounds each individual transport attempt. Zero uses a default.
	DialTimeout time.Duration
	// KeepAlive sets the QUIC keepalive period and yamux keepalive interval.
	KeepAlive time.Duration

	mu           sync.Mutex
	lastKind     Kind
	sessionCache tls.ClientSessionCache
}

// Dial connects to addr, returning a live Session. Unless ForceKind pins a
// transport, the preferred transport starts immediately and the fallback races
// after happyEyeballsDelay (or immediately if the primary fails early).
func (d *Dialer) Dial(ctx context.Context, addr string) (Session, error) {
	if strings.HasPrefix(addr, "ws://") || strings.HasPrefix(addr, "wss://") {
		if d.ForceKind != "" && d.ForceKind != KindWebSocket {
			return nil, fmt.Errorf("tunnel: a WebSocket URL requires auto or websocket transport")
		}
		return d.dialWebSocket(ctx, addr)
	}
	if d.ForceKind == KindWebSocket {
		return d.dialWebSocket(ctx, "wss://"+addr+WebSocketPath)
	}
	order := d.attemptOrder()
	if len(order) == 1 {
		s, err := d.dialKind(ctx, order[0], addr)
		if err != nil {
			return nil, fmt.Errorf("tunnel: dial %s failed: %s: %w", addr, order[0], err)
		}
		d.recordKind(s.Kind())
		return s, nil
	}
	return d.dialRace(ctx, addr, order[0], order[1])
}

func (d *Dialer) dialKind(ctx context.Context, k Kind, addr string) (Session, error) {
	switch k {
	case KindQUIC:
		return d.dialQUIC(ctx, addr)
	case KindTCP:
		return d.dialTCP(ctx, addr)
	default:
		return nil, fmt.Errorf("unknown transport kind %q", k)
	}
}

// dialRace implements Happy Eyeballs staggered racing: primary starts at t=0,
// secondary starts once happyEyeballsDelay elapses or primary fails early.
// The first healthy session wins and the losing dial is canceled immediately.
func (d *Dialer) dialRace(ctx context.Context, addr string, primary, secondary Kind) (Session, error) {
	raceCtx, cancelRace := context.WithCancel(ctx)
	defer cancelRace()

	type attempt struct {
		kind Kind
		sess Session
		err  error
	}
	resCh := make(chan attempt, 2)
	primaryFailed := make(chan struct{})

	go func() {
		s, err := d.dialKind(raceCtx, primary, addr)
		if err != nil {
			close(primaryFailed)
		}
		resCh <- attempt{kind: primary, sess: s, err: err}
	}()

	go func() {
		delay := happyEyeballsDelay
		if dt := d.dialTimeout(); dt > 0 && dt/2 < delay {
			delay = dt / 2
		}
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-raceCtx.Done():
			resCh <- attempt{kind: secondary, err: raceCtx.Err()}
			return
		case <-primaryFailed:
		case <-timer.C:
		}
		s, err := d.dialKind(raceCtx, secondary, addr)
		resCh <- attempt{kind: secondary, sess: s, err: err}
	}()

	var errs []error
	for i := 0; i < 2; i++ {
		r := <-resCh
		if r.err == nil && r.sess != nil {
			cancelRace()
			// Drain the loser asynchronously and close it if it connected late.
			if i == 0 {
				go func() {
					if other := <-resCh; other.sess != nil {
						_ = other.sess.CloseWithError(0, "dial race lost")
					}
				}()
			}
			d.recordKind(r.sess.Kind())
			return r.sess, nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", r.kind, r.err))
	}
	return nil, fmt.Errorf("tunnel: dial %s failed: %w", addr, errors.Join(errs...))
}

func (d *Dialer) recordKind(k Kind) {
	d.mu.Lock()
	d.lastKind = k
	d.mu.Unlock()
}

// attemptOrder returns the transports to try, in order. ForceKind yields a
// single entry; otherwise the preferred (or last-good) transport starts first
// and the alternate races behind it.
func (d *Dialer) attemptOrder() []Kind {
	if d.ForceKind == KindQUIC || d.ForceKind == KindTCP {
		return []Kind{d.ForceKind}
	}
	primary := d.Prefer
	if primary == "" {
		d.mu.Lock()
		last := d.lastKind
		d.mu.Unlock()
		if last == KindTCP {
			primary = KindTCP
		} else {
			primary = KindQUIC
		}
	}
	if primary == KindTCP {
		return []Kind{KindTCP, KindQUIC}
	}
	return []Kind{KindQUIC, KindTCP}
}

func (d *Dialer) dialTimeout() time.Duration {
	if d.DialTimeout > 0 {
		return d.DialTimeout
	}
	return defaultDialTimeout
}

func (d *Dialer) keepAlive() time.Duration {
	if d.KeepAlive > 0 {
		return d.KeepAlive
	}
	return defaultKeepAlive
}

// tlsClone returns a copy of TLSConfig with the trqsh ALPN token and a shared
// TLS 1.3 session cache ensured for fast reconnect handshakes.
func (d *Dialer) tlsClone() *tls.Config {
	var c *tls.Config
	if d.TLSConfig != nil {
		c = d.TLSConfig.Clone()
	} else {
		c = &tls.Config{}
	}
	if len(c.NextProtos) == 0 {
		c.NextProtos = []string{ALPNProto}
	}
	if c.ClientSessionCache == nil {
		d.mu.Lock()
		if d.sessionCache == nil {
			d.sessionCache = tls.NewLRUClientSessionCache(64)
		}
		c.ClientSessionCache = d.sessionCache
		d.mu.Unlock()
	}
	return c
}

func (d *Dialer) dialQUIC(ctx context.Context, addr string) (Session, error) {
	dctx, cancel := context.WithTimeout(ctx, d.dialTimeout())
	defer cancel()
	raddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	// On macOS, dual-stack "udp" prevents setting the DF bit required by PMTUD.
	udpNet := "udp"
	if runtime.GOOS == "darwin" {
		if raddr.IP != nil && raddr.IP.To4() != nil {
			udpNet = "udp4"
		} else {
			udpNet = "udp6"
		}
	}
	udpConn, err := net.ListenUDP(udpNet, nil)
	if err != nil {
		return nil, err
	}
	tuneUDPConn(udpConn)
	tlsConf := d.tlsClone()
	if tlsConf.ServerName == "" {
		if host, _, err := net.SplitHostPort(addr); err == nil {
			tlsConf.ServerName = host
		}
	}
	tr := &quic.Transport{Conn: udpConn}
	conn, err := tr.Dial(dctx, raddr, tlsConf, quicConfigForAddr(d.keepAlive(), raddr))
	if err != nil {
		_ = tr.Close()
		_ = udpConn.Close()
		return nil, err
	}
	// Clean up the dedicated Transport + UDP socket once the connection ends.
	go func() {
		<-conn.Context().Done()
		_ = tr.Close()
		_ = udpConn.Close()
	}()
	return newQUICSession(conn), nil
}

func (d *Dialer) dialTCP(ctx context.Context, addr string) (Session, error) {
	dctx, cancel := context.WithTimeout(ctx, d.dialTimeout())
	defer cancel()
	nd := &net.Dialer{
		KeepAliveConfig: net.KeepAliveConfig{
			Enable:   true,
			Idle:     15 * time.Second,
			Interval: 5 * time.Second,
			Count:    3,
		},
	}
	raw, err := nd.DialContext(dctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	tlsConfig := d.tlsClone()
	if tlsConfig.ServerName == "" {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			_ = raw.Close()
			return nil, err
		}
		tlsConfig.ServerName = host
	}
	tlsConn := tls.Client(raw, tlsConfig)
	if err := tlsConn.HandshakeContext(dctx); err != nil {
		_ = raw.Close()
		return nil, err
	}
	sess, err := yamux.Client(tlsConn, yamuxConfig(d.keepAlive()))
	if err != nil {
		_ = tlsConn.Close()
		return nil, err
	}
	return newYamuxSession(sess), nil
}
