package server

import (
	"net/netip"
	"strings"
	"sync"
	"time"
)

// parseAllowCIDRs parses a comma- or whitespace-separated list of IP addresses
// and CIDR blocks (e.g. "203.0.113.0/24, 198.51.100.7"). Invalid tokens are
// rejected so a typo in allow_cidrs fails closed rather than silently opening
// the tunnel to the internet.
func parseAllowCIDRs(spec string) ([]netip.Prefix, bool) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, true
	}
	fields := strings.FieldsFunc(spec, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
	out := make([]netip.Prefix, 0, len(fields))
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if strings.EqualFold(f, "cloudflare") {
			for _, c := range cloudflareRanges {
				out = append(out, netip.MustParsePrefix(c))
			}
			continue
		}
		if p, err := netip.ParsePrefix(f); err == nil {
			out = append(out, p.Masked())
			continue
		}
		if addr, err := netip.ParseAddr(f); err == nil {
			addr = addr.Unmap()
			out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
			continue
		}
		return nil, false
	}
	return out, true
}

func (bt *boundTunnel) allowsRemote(remote string) bool {
	if len(bt.allowCIDRs) == 0 {
		return true
	}
	var ip netip.Addr
	if ap, err := netip.ParseAddrPort(remote); err == nil {
		ip = ap.Addr().Unmap()
	} else if addr, err := netip.ParseAddr(strings.Trim(remote, "[]")); err == nil {
		ip = addr.Unmap()
	} else {
		return false
	}
	for _, p := range bt.allowCIDRs {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// tokenBucket enforces per-tunnel RateLimitRPS on the edge hot path.
type tokenBucket struct {
	mu     sync.Mutex
	rate   float64
	burst  float64
	tokens float64
	last   time.Time
}

func newTokenBucket(rps int) *tokenBucket {
	if rps <= 0 {
		return nil
	}
	burst := float64(rps)
	if burst < 20 {
		burst = 20
	}
	return &tokenBucket{
		rate:   float64(rps),
		burst:  burst,
		tokens: burst,
		last:   time.Now(),
	}
}

func (tb *tokenBucket) allow() bool {
	if tb == nil {
		return true
	}
	tb.mu.Lock()
	defer tb.mu.Unlock()
	now := time.Now()
	if elapsed := now.Sub(tb.last).Seconds(); elapsed > 0 {
		tb.tokens += elapsed * tb.rate
		if tb.tokens > tb.burst {
			tb.tokens = tb.burst
		}
		tb.last = now
	}
	if tb.tokens < 1 {
		return false
	}
	tb.tokens--
	return true
}
