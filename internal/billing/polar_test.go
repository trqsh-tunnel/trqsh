package billing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/trqsh-uz/trqsh/internal/api/auth"
	"github.com/trqsh-uz/trqsh/internal/api/store"
	"github.com/trqsh-uz/trqsh/internal/billing/polar"
)

var polarSecret = "whsec_" + base64.StdEncoding.EncodeToString([]byte("polar-test-signing-key"))

type fakePolar struct {
	checkouts []polar.CheckoutParams
	sessions  []polar.CustomerSessionParams
}

func (f *fakePolar) CreateCheckout(_ context.Context, p polar.CheckoutParams) (polar.Checkout, error) {
	f.checkouts = append(f.checkouts, p)
	return polar.Checkout{ID: "co_1", URL: "https://polar.test/co_1"}, nil
}
func (f *fakePolar) CreateCustomerSession(_ context.Context, p polar.CustomerSessionParams) (string, error) {
	f.sessions = append(f.sessions, p)
	return "https://polar.test/portal", nil
}

func polarService(t *testing.T) (*Service, store.Store, *fakePolar) {
	t.Helper()
	st := store.NewMemStore()
	cfg := DefaultConfig()
	cfg.PolarAccessToken = "tok"
	cfg.PolarWebhookSecret = polarSecret
	cfg.PolarProducts = map[string]PolarProduct{
		PlanPro: {Monthly: "prod_pro_m", Annual: "prod_pro_y"},
		PlanMax: {Monthly: "prod_max_m"},
	}
	fp := &fakePolar{}
	return New(st, nil, cfg, slog.New(slog.NewTextHandler(io.Discard, nil))).WithPolar(fp), st, fp
}

// polarSub describes one delivery; zero fields take the defaults in post.
type polarSub struct {
	id, typ, sub, org, external, product, status string
	at                                           time.Time
	cancelAtEnd                                  bool
}

var polarT0 = time.Now().UTC().Add(-time.Hour)

func (d polarSub) post(t *testing.T, s *Service) *httptest.ResponseRecorder {
	t.Helper()
	if d.sub == "" {
		d.sub = "psub_1"
	}
	if d.product == "" {
		d.product = "prod_pro_m"
	}
	if d.at.IsZero() {
		d.at = polarT0
	}
	meta := map[string]any{"seats": 3} // non-string metadata must decode
	if d.org != "" {
		meta["org_id"] = d.org
	}
	return postPolar(t, s, d.id, mustJSON(map[string]any{
		"type": d.typ, "timestamp": d.at.Format(time.RFC3339Nano), "api_version": "2026-10",
		"data": map[string]any{
			"id": d.sub, "status": d.status, "product_id": d.product, "customer_id": "pcus_1",
			"current_period_end":   time.Now().Add(30 * 24 * time.Hour).UTC().Format(time.RFC3339),
			"cancel_at_period_end": d.cancelAtEnd, "metadata": meta,
			"customer": map[string]any{"id": "pcus_1", "external_id": d.external},
		},
	}))
}

func postPolar(t *testing.T, s *Service, id string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/webhooks/polar", strings.NewReader(string(body)))
	req.Header = polar.SignHeaders(body, polarSecret, id, time.Now())
	rec := httptest.NewRecorder()
	s.HandlePolarWebhook(rec, req)
	return rec
}

func wantPlan(t *testing.T, st store.Store, orgID, want, when string) {
	t.Helper()
	if got := orgPlan(t, st, orgID); got != want {
		t.Fatalf("%s: plan = %q, want %q", when, got, want)
	}
}

func wantCode(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status = %d body=%s, want %d", rec.Code, rec.Body, want)
	}
}

func TestPolarSubscriptionLifecycle(t *testing.T) {
	s, st, _ := polarService(t)
	org := newOrg(t, st, PlanNone)
	at := func(m int) time.Time { return polarT0.Add(time.Duration(m) * time.Minute) }
	status := func() store.Subscription {
		sub, err := st.GetSubscriptionForOrg(context.Background(), org.ID)
		if err != nil {
			t.Fatal(err)
		}
		return sub
	}
	for i, step := range []struct {
		ev   polarSub
		plan string
	}{
		{polarSub{typ: "subscription.created", status: "trialing"}, PlanPro},
		{polarSub{typ: "subscription.active", status: "active"}, PlanPro},
		{polarSub{typ: "subscription.updated", status: "active", product: "prod_max_m"}, PlanMax}, // plan change in the portal
		{polarSub{typ: "subscription.updated", status: "active", product: "prod_pro_y"}, PlanPro},
		{polarSub{typ: "subscription.canceled", status: "active", cancelAtEnd: true}, PlanPro}, // keeps access until period end
		{polarSub{typ: "subscription.uncanceled", status: "active"}, PlanPro},
		{polarSub{typ: "subscription.past_due", status: "past_due"}, PlanPro}, // kept while Polar retries
		{polarSub{typ: "subscription.active", status: "active"}, PlanPro},
		{polarSub{typ: "subscription.revoked", status: "canceled"}, PlanNone},
	} {
		step.ev.id, step.ev.org, step.ev.at = "evt_"+string(rune('a'+i)), org.ID, at(i)
		wantCode(t, step.ev.post(t, s), http.StatusOK)
		wantPlan(t, st, org.ID, step.plan, step.ev.typ+"/"+step.ev.status)
		if got := status(); got.Status != step.ev.status || got.CancelAtPeriodEnd != step.ev.cancelAtEnd ||
			got.Provider != store.ProviderPolar || got.StripeSubID != "psub_1" {
			t.Fatalf("%s: recorded %+v", step.ev.typ, got)
		}
	}
	// Subscribing again after the end works.
	polarSub{id: "again", typ: "subscription.created", sub: "psub_2", org: org.ID, status: "active", at: at(30)}.post(t, s)
	wantPlan(t, st, org.ID, PlanPro, "resubscribe")
}

func TestPolarRevokedAlwaysEndsAccess(t *testing.T) {
	for _, status := range []string{"active", "unpaid", "canceled", "past_due"} {
		s, st, _ := polarService(t)
		org := newOrg(t, st, PlanNone)
		polarSub{id: "1", typ: "subscription.created", org: org.ID, status: "active"}.post(t, s)
		polarSub{id: "2", typ: "subscription.revoked", org: org.ID, status: status, at: polarT0.Add(time.Minute)}.post(t, s)
		wantPlan(t, st, org.ID, PlanNone, "revoked with status "+status)
	}
}

func TestPolarDuplicateEvent(t *testing.T) {
	s, st, _ := polarService(t)
	org := newOrg(t, st, PlanNone)
	ev := polarSub{id: "dup", typ: "subscription.created", org: org.ID, status: "active"}
	wantCode(t, ev.post(t, s), http.StatusOK)
	// A plan changed since then must survive the redelivery.
	if err := st.UpdateOrgPlan(context.Background(), org.ID, PlanMax); err != nil {
		t.Fatal(err)
	}
	rec := ev.post(t, s)
	wantCode(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), "duplicate_ignored") {
		t.Fatalf("body = %s", rec.Body)
	}
	wantPlan(t, st, org.ID, PlanMax, "after redelivery")
}

func TestPolarOutOfOrderEvents(t *testing.T) {
	later := polarT0.Add(time.Minute)
	t.Run("late active after revoked", func(t *testing.T) {
		s, st, _ := polarService(t)
		org := newOrg(t, st, PlanNone)
		polarSub{id: "1", typ: "subscription.created", org: org.ID, status: "active", at: polarT0.Add(-time.Minute)}.post(t, s)
		polarSub{id: "3", typ: "subscription.revoked", org: org.ID, status: "canceled", at: later}.post(t, s)
		wantCode(t, polarSub{id: "2", typ: "subscription.updated", org: org.ID, status: "active"}.post(t, s), 200)
		wantPlan(t, st, org.ID, PlanNone, "stale update")
	})
	t.Run("revoked before created", func(t *testing.T) {
		s, st, _ := polarService(t)
		org := newOrg(t, st, PlanNone)
		polarSub{id: "2", typ: "subscription.revoked", org: org.ID, status: "canceled", at: later}.post(t, s)
		polarSub{id: "1", typ: "subscription.created", org: org.ID, status: "active"}.post(t, s)
		wantPlan(t, st, org.ID, PlanNone, "created delivered last")
	})
}

func TestPolarEndOfOtherSubscriptionKeepsPlan(t *testing.T) {
	s, st, _ := polarService(t)
	org := newOrg(t, st, PlanNone)
	polarSub{id: "1", typ: "subscription.created", org: org.ID, status: "active"}.post(t, s)
	polarSub{id: "2", typ: "subscription.updated", sub: "psub_other", org: org.ID, status: "incomplete_expired", at: polarT0.Add(time.Minute)}.post(t, s)
	wantPlan(t, st, org.ID, PlanPro, "unrelated subscription ended")

	// An abandoned checkout must not take away a plan an admin granted.
	manual := newOrg(t, st, PlanMax)
	polarSub{id: "3", typ: "subscription.updated", sub: "psub_x", org: manual.ID, status: "incomplete_expired"}.post(t, s)
	wantPlan(t, st, manual.ID, PlanMax, "abandoned checkout")
}

func TestPolarWebhookRejectsUnverified(t *testing.T) {
	s, st, _ := polarService(t)
	org := newOrg(t, st, PlanNone)
	body := mustJSON(map[string]any{"type": "subscription.created", "timestamp": time.Now(),
		"data": map[string]any{"id": "x", "status": "active", "product_id": "prod_pro_m", "metadata": map[string]any{"org_id": org.ID}}})
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(body)))
	req.Header = polar.SignHeaders(body, "whsec_d3Jvbmc=", "evt", time.Now())
	rec := httptest.NewRecorder()
	s.HandlePolarWebhook(rec, req)
	wantCode(t, rec, http.StatusBadRequest)
	wantPlan(t, st, org.ID, PlanNone, "forged event")

	s.cfg.PolarWebhookSecret = ""
	wantCode(t, postPolar(t, s, "evt", body), http.StatusServiceUnavailable)
}

// Events that are not ours are acknowledged: Polar disables an endpoint after 10
// failed events in a row.
func TestPolarWebhookAcknowledgesForeignEvents(t *testing.T) {
	s, st, _ := polarService(t)
	org := newOrg(t, st, PlanNone)
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"order":         postPolar(t, s, "a", mustJSON(map[string]any{"type": "order.paid", "timestamp": time.Now(), "data": map[string]any{"id": "o"}})),
		"no org":        polarSub{id: "b", typ: "subscription.created", status: "active"}.post(t, s),
		"unknown org":   polarSub{id: "c", typ: "subscription.created", org: "org_gone", status: "active"}.post(t, s),
		"other product": polarSub{id: "d", typ: "subscription.created", external: org.ID, product: "prod_mug", status: "active"}.post(t, s),
	} {
		if rec.Code != http.StatusOK {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	wantPlan(t, st, org.ID, PlanNone, "foreign events")
	// Without metadata, the external customer ID identifies the org.
	polarSub{id: "e", typ: "subscription.created", external: org.ID, status: "active"}.post(t, s)
	wantPlan(t, st, org.ID, PlanPro, "resolved by external id")
}

func TestPolarWebhookFailureIsRetryable(t *testing.T) {
	s, st, _ := polarService(t)
	org := newOrg(t, st, PlanNone)
	ev := polarSub{id: "evt", typ: "subscription.created", org: org.ID, product: "prod_new", status: "active"}
	wantCode(t, ev.post(t, s), http.StatusInternalServerError) // paid, but not mapped
	s.cfg.PolarProducts[PlanMax] = PolarProduct{Monthly: "prod_new"}
	wantCode(t, ev.post(t, s), http.StatusOK)
	wantPlan(t, st, org.ID, PlanMax, "retry after fixing the mapping")

	org2 := newOrg(t, st, PlanNone)
	s.store = &auditFailOnceStore{Store: st, fail: true}
	ev = polarSub{id: "evt2", typ: "subscription.created", org: org2.ID, status: "active"}
	wantCode(t, ev.post(t, s), http.StatusInternalServerError)
	wantCode(t, ev.post(t, s), http.StatusOK)
	wantPlan(t, st, org2.ID, PlanPro, "retry after a database failure")
}

// Late events of a former Stripe subscription must not touch a Polar one.
func TestStripeEventsLeaveLivePolarSubscriptionAlone(t *testing.T) {
	s, st, _ := testService(t)
	s.cfg.PolarWebhookSecret = polarSecret
	s.cfg.PolarProducts = map[string]PolarProduct{PlanMax: {Monthly: "prod_max_m"}}
	org := newOrg(t, st, PlanNone)
	postWebhook(t, s, "whsec_test", subEvent("s1", "customer.subscription.created", org.ID, "cus_1", "price_pro_m", "active"))
	polarSub{id: "p1", typ: "subscription.created", org: org.ID, product: "prod_max_m", status: "active"}.post(t, s)
	for _, body := range [][]byte{
		invoiceEvent("s2", "invoice.payment_failed", "cus_1"),
		subEvent("s3", "customer.subscription.updated", org.ID, "cus_1", "price_pro_m", "active"),
		subEvent("s4", "customer.subscription.deleted", org.ID, "cus_1", "price_pro_m", "canceled"),
	} {
		wantCode(t, postWebhook(t, s, "whsec_test", body), http.StatusOK)
	}
	wantPlan(t, st, org.ID, PlanMax, "after late Stripe events")
	if sub, _ := st.GetSubscriptionForOrg(context.Background(), org.ID); sub.Status != "active" || sub.StripeSubID != "psub_1" {
		t.Fatalf("subscription = %+v", sub)
	}
}

// --- checkout / portal ---

func call(h http.HandlerFunc, orgID, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	req = req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{OrgID: orgID}))
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func TestPolarCheckoutAndPortal(t *testing.T) {
	s, st, fp := polarService(t)
	org := newOrg(t, st, PlanNone)

	wantCode(t, call(s.HandlePortal, org.ID, ""), http.StatusBadRequest) // nothing to manage yet
	wantCode(t, call(s.HandleCheckout, org.ID, `{"plan":"max","cadence":"annual"}`), http.StatusBadRequest)
	wantCode(t, call(s.HandleCheckout, org.ID, `{"plan":"payg","cadence":"metered"}`), http.StatusBadRequest)

	rec := call(s.HandleCheckout, org.ID, `{"plan":"pro","cadence":"annual"}`)
	wantCode(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), "https://polar.test/co_1") {
		t.Fatalf("body = %s", rec.Body)
	}
	p := fp.checkouts[0]
	if p.ProductID != "prod_pro_y" || p.ExternalCustomerID != org.ID || p.Metadata["org_id"] != org.ID || p.TrialDays != 7 || p.DisableTrial {
		t.Fatalf("checkout params = %+v", p)
	}

	polarSub{id: "1", typ: "subscription.created", org: org.ID, status: "active"}.post(t, s)
	wantCode(t, call(s.HandleCheckout, org.ID, `{"plan":"max"}`), http.StatusConflict) // would bill twice
	wantCode(t, call(s.HandlePortal, org.ID, ""), http.StatusOK)
	if got := fp.sessions[0]; got.CustomerID != "pcus_1" {
		t.Fatalf("portal params = %+v", got)
	}

	polarSub{id: "2", typ: "subscription.revoked", org: org.ID, status: "canceled", at: polarT0.Add(time.Minute)}.post(t, s)
	wantCode(t, call(s.HandleCheckout, org.ID, `{"plan":"pro"}`), http.StatusOK)
	if p := fp.checkouts[1]; !p.DisableTrial || p.TrialDays != 0 {
		t.Fatalf("resubscribing must not grant a second trial: %+v", p)
	}
	wantCode(t, call(s.HandlePortal, org.ID, ""), http.StatusOK) // old invoices stay reachable
}

// Every plan starts with the trial, but an org gets it once: a plan it was given
// for a limited time counts too.
func TestTrialIsOncePerOrg(t *testing.T) {
	s, st, fp := polarService(t)
	fresh, had := newOrg(t, st, PlanNone), newOrg(t, st, PlanNone)
	past := time.Now().Add(-time.Hour)
	if err := st.SetOrgPlan(context.Background(), had.ID, PlanPro, &past); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		org   string
		trial int
	}{{fresh.ID, 7}, {had.ID, 0}} {
		var got struct {
			Plan  string `json:"plan"`
			Trial int    `json:"trial_days"`
		}
		rec := call(s.HandleSubscription, tc.org, "")
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Trial != tc.trial || got.Plan != PlanNone {
			t.Fatalf("subscription = %s (%v), want plan none and trial_days %d", rec.Body, err, tc.trial)
		}
		wantCode(t, call(s.HandleCheckout, tc.org, `{"plan":"max"}`), http.StatusOK)
		if p := fp.checkouts[len(fp.checkouts)-1]; p.TrialDays != tc.trial || p.DisableTrial != (tc.trial == 0) {
			t.Fatalf("max checkout = %+v, want %d trial days", p, tc.trial)
		}
	}
}

// Without a provider nobody can buy a plan, so nobody may be locked out. A chosen
// provider with a missing key is a mistake and must not open the service.
// The Max plan used to be called Team: settings, links and apps that still say so
// must keep working.
func TestFormerPlanNameStillWorks(t *testing.T) {
	t.Setenv("TRQSH_POLAR_PRODUCT_TEAM_MONTHLY", "old_m")
	t.Setenv("TRQSH_POLAR_PRODUCT_TEAM_ANNUAL", "old_y")
	t.Setenv("TRQSH_POLAR_PRODUCT_MAX_ANNUAL", "new_y")
	if got := LoadConfig().PolarProducts[PlanMax]; got != (PolarProduct{Monthly: "old_m", Annual: "new_y"}) {
		t.Fatalf("max products = %+v, want the new name to win over the old", got)
	}
	s, st, fp := polarService(t)
	org := newOrg(t, st, PlanNone)
	wantCode(t, call(s.HandleCheckout, org.ID, `{"plan":"team"}`), http.StatusOK)
	if fp.checkouts[0].ProductID != "prod_max_m" {
		t.Fatalf("checkout = %+v, want the Max product", fp.checkouts[0])
	}
}

func TestPlanOfWithoutBilling(t *testing.T) {
	past := time.Now().Add(-time.Hour)
	for name, tc := range map[string]struct {
		cfg  Config
		org  store.Org
		want string
	}{
		"self-hosted, no plan":      {Config{}, store.Org{Plan: PlanNone}, PlanPro},
		"self-hosted, lapsed grant": {Config{}, store.Org{Plan: PlanMax, PlanExpiresAt: &past}, PlanPro},
		"self-hosted, max":          {Config{}, store.Org{Plan: PlanMax}, PlanMax},
		"selling, no plan":          {Config{PolarAccessToken: "t"}, store.Org{Plan: PlanNone}, PlanNone},
		"selling, removed plan":     {Config{PolarAccessToken: "t"}, store.Org{Plan: "free"}, PlanNone},
		"selling, former code":      {Config{PolarAccessToken: "t"}, store.Org{Plan: "team"}, PlanMax},
		"provider without key":      {Config{Provider: "polar"}, store.Org{Plan: PlanNone}, PlanNone},
	} {
		if got := (&Service{cfg: tc.cfg}).PlanOf(tc.org); got != tc.want {
			t.Errorf("%s: plan = %s, want %s", name, got, tc.want)
		}
	}

	// An end date is shown only where something ends.
	soon := time.Now().Add(time.Hour)
	selfHosted, selling := &Service{}, &Service{cfg: Config{PolarAccessToken: "t"}}
	pro, max := store.Org{Plan: PlanPro, PlanExpiresAt: &soon}, store.Org{Plan: PlanMax, PlanExpiresAt: &soon}
	if selfHosted.PlanEnds(pro) != nil || selfHosted.PlanEnds(max) == nil || selling.PlanEnds(pro) == nil {
		t.Error("PlanEnds must report an end only where access changes")
	}
}

func TestActiveProvider(t *testing.T) {
	for _, tc := range []struct {
		provider, stripeKey, polarToken, want string
	}{
		{"", "", "", ""},
		{"", "sk", "", "stripe"},
		{"", "", "tok", "polar"},
		{"", "sk", "tok", "stripe"}, // adding Polar keys changes nothing by itself
		{"polar", "sk", "tok", "polar"},
		{"stripe", "sk", "tok", "stripe"},
		{"polar", "sk", "", ""},
		{"paddle", "sk", "tok", ""},
	} {
		c := Config{Provider: tc.provider, SecretKey: tc.stripeKey, PolarAccessToken: tc.polarToken}
		if got := c.ActiveProvider(); got != tc.want {
			t.Errorf("%+v: got %q", tc, got)
		}
		if c.Enabled() != (tc.want != "") {
			t.Errorf("%+v: Enabled = %v", tc, c.Enabled())
		}
	}
}

func TestLoadConfigPolar(t *testing.T) {
	t.Setenv("TRQSH_BILLING_PROVIDER", "Polar")
	t.Setenv("TRQSH_POLAR_ACCESS_TOKEN", " tok ")
	t.Setenv("TRQSH_POLAR_SERVER", "sandbox")
	t.Setenv("TRQSH_POLAR_PRODUCT_PRO_MONTHLY", "p1")
	t.Setenv("TRQSH_BILLING_CANCEL_URL", "https://custom/cancel")
	c := LoadConfig().WithAppURL("https://app.trqsh.uz/")
	if c.ActiveProvider() != "polar" || c.PolarAccessToken != "tok" || !c.PolarSandbox() || c.ProductID(PlanPro, "monthly") != "p1" {
		t.Fatalf("config = %+v", c)
	}
	if c.SuccessURL != "https://app.trqsh.uz/billing?status=success" || c.CancelURL != "https://custom/cancel" ||
		c.PortalReturnURL != "https://app.trqsh.uz/billing" {
		t.Fatalf("urls = %q %q %q", c.SuccessURL, c.CancelURL, c.PortalReturnURL)
	}
	if n := len(c.Problems()); n != 4 { // webhook secret + 3 products
		t.Fatalf("problems = %q", c.Problems())
	}
}
