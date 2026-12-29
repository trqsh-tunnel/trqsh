package agent

import (
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"strings"
)

// HAProxy PROXY protocol v2 signature (12 bytes).
var proxyV2Sig = [12]byte{0x0D, 0x0A, 0x0D, 0x0A, 0x00, 0x0D, 0x0A, 0x51, 0x55, 0x49, 0x54, 0x0A}

// encodeProxyHeader builds a PROXY protocol v1 or v2 header conveying the real
// public visitor address (remoteStr) to a local TCP/TLS service. Returns nil
// if version is empty or unrecognized.
func encodeProxyHeader(version, remoteStr string, localDst net.Addr) []byte {
	switch strings.ToLower(strings.TrimSpace(version)) {
	case "v1", "1":
		return encodeProxyV1(remoteStr, localDst)
	case "v2", "2":
		return encodeProxyV2(remoteStr, localDst)
	default:
		return nil
	}
}

func encodeProxyV1(remoteStr string, localDst net.Addr) []byte {
	sa, serr := netip.ParseAddrPort(remoteStr)
	da, derr := netip.ParseAddrPort(localDst.String())
	if serr != nil || derr != nil {
		return []byte("PROXY UNKNOWN\r\n")
	}
	s, d := sa.Addr().Unmap(), da.Addr().Unmap()
	fam := "TCP4"
	if s.Is6() || d.Is6() {
		fam = "TCP6"
		s, d = netip.AddrFrom16(s.As16()), netip.AddrFrom16(d.As16())
	}
	return []byte(fmt.Sprintf("PROXY %s %s %s %d %d\r\n", fam, s, d, sa.Port(), da.Port()))
}

func encodeProxyV2(remoteStr string, localDst net.Addr) []byte {
	sa, serr := netip.ParseAddrPort(remoteStr)
	da, derr := netip.ParseAddrPort(localDst.String())
	if serr != nil || derr != nil {
		// Version 2, LOCAL/UNSPEC command (16 bytes header, 0 address payload).
		hdr := make([]byte, 16)
		copy(hdr[:12], proxyV2Sig[:])
		hdr[12] = 0x20
		hdr[13] = 0x00
		return hdr
	}
	s, d := sa.Addr().Unmap(), da.Addr().Unmap()
	if s.Is4() && d.Is4() {
		out := make([]byte, 16+12)
		copy(out[:12], proxyV2Sig[:])
		out[12] = 0x21 // v2 + PROXY
		out[13] = 0x11 // AF_INET + STREAM
		binary.BigEndian.PutUint16(out[14:16], 12)
		s4, d4 := s.As4(), d.As4()
		copy(out[16:20], s4[:])
		copy(out[20:24], d4[:])
		binary.BigEndian.PutUint16(out[24:26], sa.Port())
		binary.BigEndian.PutUint16(out[26:28], da.Port())
		return out
	}
	// IPv6 (including IPv4-mapped when mixed).
	out := make([]byte, 16+36)
	copy(out[:12], proxyV2Sig[:])
	out[12] = 0x21 // v2 + PROXY
	out[13] = 0x21 // AF_INET6 + STREAM
	binary.BigEndian.PutUint16(out[14:16], 36)
	s16, d16 := s.As16(), d.As16()
	copy(out[16:32], s16[:])
	copy(out[32:48], d16[:])
	binary.BigEndian.PutUint16(out[48:50], sa.Port())
	binary.BigEndian.PutUint16(out[50:52], da.Port())
	return out
}
