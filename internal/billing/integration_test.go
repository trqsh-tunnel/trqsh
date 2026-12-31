package billing_test

import (
	"context"
	"testing"
	"time"

	"github.com/trqsh-uz/trqsh/internal/api"
	"github.com/trqsh-uz/trqsh/internal/api/auth"
	"github.com/trqsh-uz/trqsh/internal/api/store"
	"github.com/trqsh-uz/trqsh/internal/billing"
	"github.com/trqsh-uz/trqsh/pkg/authz"
	"github.com/trqsh-uz/trqsh/pkg/proto"
)

// TestUpgradeLiftsEntitlements proves the Qadam 6 gate end to end through Part
// 05's CheckBind with Part 07 quota wired in: an org without a plan is denied (plan
// gate); on Pro it opens tunnels until its bandwidth
// quota is used up (billing gate), and an upgrade to Team lifts that.
func TestUpgradeLiftsEntitlements(t *testing.T) {
	st := store.NewMemStore()
	a := auth.New(st, "test-secret")
	ent := api.NewEntitlements(a, st, "lvh.me")
	ent.SetQuota(billing.New(st, nil, billing.DefaultConfig(), nil))

	ctx := context.Background()
	org, err := st.CreateOrg(ctx, store.Org{Name: "acme", Plan: billing.PlanNone})
	if err != nil {
		t.Fatal(err)
	}
	gen, err := auth.GenerateAPIKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAPIKey(ctx, store.APIKey{OrgID: org.ID, Prefix: gen.Prefix, Hash: gen.Hash}); err != nil {
		t.Fatal(err)
	}
	key := gen.Full

	bind := func(typ string) authz.Decision {
		t.Helper()
		dec, err := ent.CheckBind(ctx, authz.BindRequest{APIKey: key, Type: typ})
		if err != nil {
			t.Fatal(err)
		}
		return dec
	}
	if dec := bind("http"); dec.Allow || dec.ErrorCode != proto.CodePlanForbids {
		t.Fatalf("no plan: allow=%v code=%s, want deny PLAN_FORBIDS", dec.Allow, dec.ErrorCode)
	}

	// Subscribe to Pro (what a provider webhook does).
	if err := st.UpdateOrgPlan(ctx, org.ID, billing.PlanPro); err != nil {
		t.Fatal(err)
	}
	for _, typ := range []string{"http", "udp"} {
		if dec := bind(typ); !dec.Allow {
			t.Fatalf("pro %s should be allowed: %s", typ, dec.ErrorCode)
		}
	}

	// Push past the 200 GB Pro cap -> denied by the billing quota gate.
	_ = st.UpsertUsage(ctx, store.UsageRecord{
		OrgID: org.ID, BytesIn: 150 * billing.GB, BytesOut: 60 * billing.GB, WindowEnd: time.Now(),
	})
	if dec := bind("http"); dec.Allow || dec.ErrorCode != proto.CodeQuotaBandwidth {
		t.Fatalf("over quota: allow=%v code=%s, want deny QUOTA_BANDWIDTH", dec.Allow, dec.ErrorCode)
	}

	// Team's 1 TB fits it again.
	if err := st.UpdateOrgPlan(ctx, org.ID, billing.PlanTeam); err != nil {
		t.Fatal(err)
	}
	if dec := bind("http"); !dec.Allow {
		t.Fatalf("team should be allowed: %s", dec.ErrorCode)
	}
}
