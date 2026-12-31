package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/trqsh-uz/trqsh/internal/api/auth"
	"github.com/trqsh-uz/trqsh/internal/api/store"
	"github.com/trqsh-uz/trqsh/pkg/authz"
	"github.com/trqsh-uz/trqsh/pkg/proto"
)

func setupOrgKey(t *testing.T, plan string) (*Entitlements, store.Store, string, string) {
	t.Helper()
	st := store.NewMemStore()
	a := auth.New(st, "test-secret")
	ent := NewEntitlements(a, st, "lvh.me")
	org, err := st.CreateOrg(context.Background(), store.Org{Name: "t", Plan: plan})
	if err != nil {
		t.Fatal(err)
	}
	gen, err := auth.GenerateAPIKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAPIKey(context.Background(), store.APIKey{OrgID: org.ID, Prefix: gen.Prefix, Hash: gen.Hash}); err != nil {
		t.Fatal(err)
	}
	return ent, st, gen.Full, org.ID
}

func TestAuthenticate(t *testing.T) {
	ent, _, key, orgID := setupOrgKey(t, PlanTeam)
	acct, plan, err := ent.Authenticate(context.Background(), key)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if acct != orgID || plan != PlanTeam {
		t.Fatalf("got (%s,%s), want (%s,team)", acct, plan, orgID)
	}
	if _, _, err := ent.Authenticate(context.Background(), "tq_live_bogus_key"); err == nil {
		t.Fatal("expected error for bogus key")
	}
}

// TestPlanExpiryEndsAccess is the regression test for the "expire date doesn't
// work" bug: a plan with a past expiry must stop granting access at the edge's
// enforcement point (Authenticate/CheckBind).
func TestPlanExpiryEndsAccess(t *testing.T) {
	ent, st, key, orgID := setupOrgKey(t, PlanPro)
	ent.SetPlans(ent.planOf, "https://app.example.test/billing")

	// Active grant (expiry in the future): plan is Pro, UDP allowed.
	future := time.Now().Add(24 * time.Hour)
	if err := st.SetOrgPlan(context.Background(), orgID, PlanPro, &future); err != nil {
		t.Fatal(err)
	}
	if _, plan, _ := ent.Authenticate(context.Background(), key); plan != PlanPro {
		t.Fatalf("active grant: plan = %s, want pro", plan)
	}
	if dec, _ := ent.CheckBind(context.Background(), authz.BindRequest{APIKey: key, Type: "udp"}); !dec.Allow {
		t.Fatalf("active pro should allow UDP: %s", dec.ErrorCode)
	}

	past := time.Now().Add(-time.Minute)
	if err := st.SetOrgPlan(context.Background(), orgID, PlanPro, &past); err != nil {
		t.Fatal(err)
	}
	if _, plan, _ := ent.Authenticate(context.Background(), key); plan != PlanNone {
		t.Fatalf("expired grant: plan = %s, want none", plan)
	}
	dec, _ := ent.CheckBind(context.Background(), authz.BindRequest{APIKey: key, Type: "http"})
	if dec.Allow || dec.ErrorCode != proto.CodePlanForbids {
		t.Fatalf("expired grant: allow=%v code=%s, want a %s denial", dec.Allow, dec.ErrorCode, proto.CodePlanForbids)
	}
	if !strings.Contains(dec.ErrorMessage, "has ended") || !strings.Contains(dec.ErrorMessage, "https://app.example.test/billing") {
		t.Fatalf("message = %q, want what happened and where to go", dec.ErrorMessage)
	}
}

// Without a plan nothing opens, whatever is stored: a new org, a leftover of the
// removed Free plan, or a code this version does not know.
func TestCheckBindNeedsAPlan(t *testing.T) {
	for _, stored := range []string{"", PlanNone, "free", "bogus"} {
		ent, _, key, _ := setupOrgKey(t, stored)
		for _, typ := range []string{"http", "https", "tcp", "tls", "udp"} {
			dec, err := ent.CheckBind(context.Background(), authz.BindRequest{APIKey: key, Type: typ})
			if err != nil || dec.Allow || dec.ErrorCode != proto.CodePlanForbids || dec.Plan != PlanNone {
				t.Errorf("plan %q, %s: %+v (%v), want a %s denial", stored, typ, dec, err, proto.CodePlanForbids)
			}
		}
	}
}

func TestCheckBindDeniesUnreservedSubdomain(t *testing.T) {
	ent, _, key, _ := setupOrgKey(t, PlanPro)
	dec, _ := ent.CheckBind(context.Background(), authz.BindRequest{APIKey: key, Type: "http", Subdomain: "demo"})
	if dec.Allow {
		t.Fatal("should deny an unreserved specific subdomain")
	}
	if dec.ErrorCode != proto.CodeSubdomainForbidden {
		t.Fatalf("code = %s, want %s", dec.ErrorCode, proto.CodeSubdomainForbidden)
	}
}

func TestCheckBindAllowsReservedSubdomain(t *testing.T) {
	ent, st, key, orgID := setupOrgKey(t, PlanPro)
	if _, err := st.ReserveSubdomain(context.Background(), store.ReservedSubdomain{OrgID: orgID, Subdomain: "demo"}); err != nil {
		t.Fatal(err)
	}
	dec, _ := ent.CheckBind(context.Background(), authz.BindRequest{APIKey: key, Type: "http", Subdomain: "demo"})
	if !dec.Allow {
		t.Fatalf("reserved subdomain should be allowed: %s", dec.ErrorCode)
	}
}

func TestCheckBindAssignsRandomSubdomain(t *testing.T) {
	ent, _, key, _ := setupOrgKey(t, PlanPro)
	dec, _ := ent.CheckBind(context.Background(), authz.BindRequest{APIKey: key, Type: "http"})
	if !dec.Allow || dec.AssignedSubdomain == "" {
		t.Fatalf("expected allow + assigned subdomain, got allow=%v sub=%q", dec.Allow, dec.AssignedSubdomain)
	}
}

func TestCheckBindProAllowsUDP(t *testing.T) {
	ent, _, key, _ := setupOrgKey(t, PlanPro)
	dec, _ := ent.CheckBind(context.Background(), authz.BindRequest{APIKey: key, Type: "udp"})
	if !dec.Allow {
		t.Fatalf("pro plan should allow UDP: %s", dec.ErrorCode)
	}
	if !dec.Limits.AllowUDP {
		t.Fatal("pro limits should allow UDP")
	}
}

func TestCheckBindCustomDomainVerification(t *testing.T) {
	ent, st, key, orgID := setupOrgKey(t, PlanPro)
	// Unverified → denied.
	if _, err := st.AddCustomDomain(context.Background(), store.CustomDomain{OrgID: orgID, Domain: "app.example.com", VerifyToken: "t"}); err != nil {
		t.Fatal(err)
	}
	dec, _ := ent.CheckBind(context.Background(), authz.BindRequest{APIKey: key, Type: "http", CustomHost: "app.example.com"})
	if dec.Allow {
		t.Fatal("unverified custom domain should be denied")
	}
	if dec.ErrorCode != proto.CodeDomainUnverified {
		t.Fatalf("code = %s, want %s", dec.ErrorCode, proto.CodeDomainUnverified)
	}
	// Verify → allowed.
	d, _ := st.GetCustomDomainByName(context.Background(), "app.example.com")
	if err := st.VerifyCustomDomain(context.Background(), d.ID, orgID, time.Now()); err != nil {
		t.Fatal(err)
	}
	dec2, _ := ent.CheckBind(context.Background(), authz.BindRequest{APIKey: key, Type: "http", CustomHost: "app.example.com"})
	if !dec2.Allow {
		t.Fatalf("verified custom domain should be allowed: %s", dec2.ErrorCode)
	}
}

func TestReportUsage(t *testing.T) {
	ent, st, _, orgID := setupOrgKey(t, PlanPro)
	err := ent.ReportUsage(context.Background(), authz.Usage{AccountID: orgID, TunnelID: "t1", BytesIn: 100, BytesOut: 200, Requests: 3})
	if err != nil {
		t.Fatalf("ReportUsage: %v", err)
	}
	u, _ := st.UsageForOrg(context.Background(), orgID, time.Time{})
	if u.BytesIn != 100 || u.BytesOut != 200 || u.Requests != 3 {
		t.Fatalf("usage not recorded: %+v", u)
	}
}
