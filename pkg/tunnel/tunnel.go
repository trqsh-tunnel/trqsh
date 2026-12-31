package tunnel

import (
	"context"
	"net"
	"time"
)

// Kind identifies which underlying transport a session negotiated.
type Kind string

const (
	KindQUIC      Kind = "quic"
	KindTCP       Kind = "tcp"
	KindWebSocket Kind = "websocket"
)

// ALPNProto is the ALPN token negotiated for both QUIC and TLS-TCP sessions,
// so intermediaries and servers can distinguish the protocol version.
const ALPNProto = "trqsh/1"

// Transport tuning applied when the corresponding Dialer/Listen field is zero.
const (
	defaultDialTimeout  = 10 * time.Second
	defaultKeepAlive    = 5 * time.Second
	defaultMaxIdle      = 20 * time.Second
	happyEyeballsDelay  = 250 * time.Millisecond
	tcpHandshakeTimeout = 10 * time.Second
)

// Socket & multiplexer tuning shared across dialer and listener.
const (
	// 7.5 MiB matches quic-go's recommended UDP socket buffer for high-BDP links.
	defaultUDPSocketBuffer = 7500 * 1024

	// Raised yamux windows so TCP/WebSocket fallback isn't capped at the
	// 256 KiB default (~20 Mbps on 100 ms RTT).
	yamuxMaxStreamWindow = 4 << 20 // 4 MiB
	yamuxAcceptBacklog   = 2048

	// Conservative RFC 9221 QUIC datagram payload cap (leaves headroom for
	// IPv4/IPv6 + UDP + QUIC headers without triggering DatagramTooLargeError).
	quicMaxDatagramPayload = 1180

	// Conservative initial QUIC packet sizes prevent IP fragmentation on
	// PPPoE/VPN/mobile paths while PMTUD probes up to full link MTU.
	quicInitialPacketSizeIPv4 uint16 = 1232
	quicInitialPacketSizeIPv6 uint16 = 1252
)

// QUIC flow-control and stream tuning, shared by the dialer and the listener.
// quic-go's zero-value defaults are deliberately conservative (512 KB initial
// receive windows, 100 concurrent streams). Because the edge opens one data
// stream per public request, a single busy page can need far more than 100
// concurrent streams, and the small windows throttle the throughput ramp on a
// real edge↔agent internet link. Raising them keeps one session fast under load.
const (
	quicInitialStreamWindow = 4 << 20  // 4 MB
	quicMaxStreamWindow     = 16 << 20 // 16 MB
	quicInitialConnWindow   = 8 << 20  // 8 MB
	quicMaxConnWindow       = 64 << 20 // 64 MB
	quicMaxIncomingStreams  = 1 << 20  // high concurrency ceiling per session
)

// Stream is one multiplexed, bidirectional channel within a Session. It behaves
// as a net.Conn so callers can io.Copy raw bytes across it.
type Stream interface {
	net.Conn
	// ID returns the underlying mux stream id (for logs/metrics).
	ID() uint64
}

// Abort ends a stream as failed, so the peer's reads return an error instead of
// a clean end. Only QUIC can say that; on TCP the stream is just closed.
func Abort(st Stream) {
	if q, ok := st.(*quicStream); ok {
		q.CancelWrite(streamAborted)
		return
	}
	_ = st.Close()
}

// Session is a multiplexed connection between the agent and the edge. The agent
// opens the control stream first (OpenStream); the edge opens data streams
// toward the agent (which AcceptStreams them). Callers never branch on Kind
// except for metrics — the two transports are behaviourally identical.
type Session interface {
	OpenStream(ctx context.Context) (Stream, error)
	AcceptStream(ctx context.Context) (Stream, error)
	Kind() Kind
	RemoteAddr() net.Addr
	CloseWithError(code uint32, msg string) error
	// Context is canceled when the session dies.
	Context() context.Context
}

// DatagramSession is optionally implemented by transports that support
// unreliable RFC 9221 datagrams (QUIC). Callers type-assert Session to
// DatagramSession for low-latency UDP forwarding without head-of-line blocking,
// falling back to framed streams on TCP/WebSocket transports.
type DatagramSession interface {
	SendDatagram(payload []byte) error
	ReceiveDatagram(ctx context.Context) ([]byte, error)
	MaxDatagramPayloadSize() int
}

// Listener accepts agent sessions arriving over QUIC and/or TCP on the edge.
type Listener interface {
	Accept(ctx context.Context) (Session, error)
	Addr() net.Addr
	Close() error
}
