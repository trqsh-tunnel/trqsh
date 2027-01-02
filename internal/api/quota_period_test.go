package api_test

import (
	"context"
	"testing"
	"time"

	"github.com/trqsh-uz/trqsh/internal/api"
	"github.com/trqsh-uz/trqsh/internal/entitlerpc"
	"github.com/trqsh-uz/trqsh/pkg/authz"
)

// The plan's bandwidth limit has to hold for tunnels that are already open, not
// only for new ones: the sync names the sessions of an org that used it up.
func TestTunnelSyncEndsSessionsOverQuota(t *testing.T) {
	sellPlans(t)
	h := newAdminHarness(t)
	client := entitlerpc.NewClient(h.ts.URL, api.DefaultConfig().InternalToken)
	ctx := context.Background()

	_, key := signupAndKey(t, h.ts, "heavy@example.com")
	h.mustDo("POST", "/v1/admin/grant", map[string]any{"email": "heavy@example.com", "plan": "pro", "months": 1}, nil, 200)
	acct, _, err := client.Authenticate(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.ReportTunnel(ctx, entitlerpc.TunnelReport{Action: "open", EdgeID: "edge-1", SessionID: "sess", TunnelID: "t", AccountID: acct, Type: "tcp", At: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	ended := func() []string {
		t.Helper()
		res, err := client.SyncTunnels(ctx, entitlerpc.TunnelSync{EdgeID: "edge-1", At: time.Now(), Live: []entitlerpc.TunnelRef{{SessionID: "sess", TunnelID: "t"}}})
		if err != nil {
			t.Fatal(err)
		}
		return res.EndedSessions
	}
	report := func(id string, bytes int64, at time.Time) {
		t.Helper()
		if err := client.ReportUsage(ctx, authz.Usage{EventID: id, AccountID: acct, TunnelID: "t", BytesOut: bytes, WindowStart: at.Add(-time.Second), WindowEnd: at}); err != nil {
			t.Fatal(err)
		}
	}

	// Last month's traffic does not count against this month.
	report("old", 500<<30, time.Now().AddDate(0, -1, -1))
	report("now", 199<<30, time.Now())
	if got := ended(); len(got) != 0 {
		t.Fatalf("ended under the 200 GB limit: %v", got)
	}
	report("over", 2<<30, time.Now())
	if got := ended(); len(got) != 1 || got[0] != "sess" {
		t.Fatalf("ended over the limit = %v, want [sess]", got)
	}
}
