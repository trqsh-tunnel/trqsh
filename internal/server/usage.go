package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/trqsh-uz/trqsh/pkg/authz"
)

// usageKey identifies a metering bucket.
type usageKey struct {
	accountID string
	tunnelID  string
}

type usageBucket struct {
	eventID     string
	accountID   string
	tunnelID    string
	windowStart time.Time
	bytesIn     atomic.Int64
	bytesOut    atomic.Int64
	requests    atomic.Int64
}

// usageAgg aggregates per-account/per-tunnel traffic in short windows and
// flushes them to the entitlements plane (billing) via ReportUsage.
type usageAgg struct {
	ent   authz.Entitlements
	every time.Duration

	mu         sync.RWMutex
	flushMu    sync.Mutex
	pending    []*authz.Usage
	spoolDir   string
	redisSpool *redisUsageSpool
	windows    map[usageKey]*usageBucket
	stop       chan struct{}
	wg         sync.WaitGroup
}

func newUsageAgg(ent authz.Entitlements, every time.Duration) *usageAgg {
	return &usageAgg{
		ent:     ent,
		every:   every,
		windows: make(map[usageKey]*usageBucket),
		stop:    make(chan struct{}),
	}
}

// record adds traffic to the current window for an account/tunnel using an
// RLock + atomic fast path so concurrent request/packet goroutines do not
// contend on an exclusive mutex.
func (u *usageAgg) record(accountID, tunnelID string, bytesIn, bytesOut, requests int64) {
	if accountID == "" {
		return
	}
	k := usageKey{accountID: accountID, tunnelID: tunnelID}
	u.mu.RLock()
	b := u.windows[k]
	if b != nil {
		b.bytesIn.Add(bytesIn)
		b.bytesOut.Add(bytesOut)
		b.requests.Add(requests)
		u.mu.RUnlock()
		return
	}
	u.mu.RUnlock()

	u.mu.Lock()
	b = u.windows[k]
	if b == nil {
		var nonce [16]byte
		_, _ = rand.Read(nonce[:])
		b = &usageBucket{
			eventID:     "usage_" + hex.EncodeToString(nonce[:]),
			accountID:   accountID,
			tunnelID:    tunnelID,
			windowStart: time.Now(),
		}
		u.windows[k] = b
	}
	b.bytesIn.Add(bytesIn)
	b.bytesOut.Add(bytesOut)
	b.requests.Add(requests)
	u.mu.Unlock()
}

// run flushes accumulated windows on a ticker until Stop.
func (u *usageAgg) run() {
	u.wg.Add(1)
	go func() {
		defer u.wg.Done()
		t := time.NewTicker(u.every)
		defer t.Stop()
		for {
			select {
			case <-u.stop:
				u.flush()
				return
			case <-t.C:
				u.flush()
			}
		}
	}()
}

const usageFlushWorkers = 8

func (u *usageAgg) flush() {
	u.flushMu.Lock()
	defer u.flushMu.Unlock()
	u.mu.Lock()
	now := time.Now()
	prev := u.windows
	u.windows = make(map[usageKey]*usageBucket)
	u.mu.Unlock()

	for _, b := range prev {
		u.pending = append(u.pending, &authz.Usage{
			EventID:     b.eventID,
			AccountID:   b.accountID,
			TunnelID:    b.tunnelID,
			BytesIn:     b.bytesIn.Load(),
			BytesOut:    b.bytesOut.Load(),
			Requests:    b.requests.Load(),
			WindowStart: b.windowStart,
			WindowEnd:   now,
		})
	}

	failed := make([]*authz.Usage, 0)
	ready := make([]*authz.Usage, 0, len(u.pending))
	// Persist the entire snapshot before any network request can stall. A slow
	// API must not leave the remaining frozen batches only in process memory.
	for _, w := range u.pending {
		if w.BytesIn == 0 && w.BytesOut == 0 && w.Requests == 0 {
			continue
		}
		if err := u.persistWindow(w); err != nil {
			slog.Error("usage spool write failed", "err", err)
			failed = append(failed, w)
			continue
		}
		ready = append(ready, w)
	}
	if len(ready) == 0 {
		u.pending = failed
		return
	}

	workers := usageFlushWorkers
	if len(ready) < workers {
		workers = len(ready)
	}
	jobs := make(chan *authz.Usage, len(ready))
	for _, w := range ready {
		jobs <- w
	}
	close(jobs)

	var (
		failMu sync.Mutex
		wg     sync.WaitGroup
	)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for w := range jobs {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				err := u.ent.ReportUsage(ctx, *w)
				cancel()
				if err == nil {
					err = u.removeWindow(w)
				}
				if err != nil {
					failMu.Lock()
					failed = append(failed, w)
					failMu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	u.pending = failed
}

// Stop flushes and stops the aggregator.
func (u *usageAgg) Stop() {
	close(u.stop)
	u.wg.Wait()
}
