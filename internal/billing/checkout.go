package billing

import (
	"errors"
	"net/http"

	"github.com/trqsh-uz/trqsh/internal/api/store"
	"github.com/trqsh-uz/trqsh/internal/billing/stripe"
)

// HandleCheckout creates a checkout session with the active provider for the
// caller's org to subscribe to a target plan, and returns its URL.
//
//	POST /v1/billing/checkout  {"plan":"pro","cadence":"monthly"}
//	-> 200 {"url":"https://...","session_id":"..."}
func (s *Service) HandleCheckout(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.Enabled() {
		writeError(w, http.StatusServiceUnavailable, ErrBillingDisabled.Error())
		return
	}
	var req struct {
		Plan    string `json:"plan"`
		Cadence string `json:"cadence"` // "monthly" | "annual" | "metered"
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Cadence == "" {
		req.Cadence = "monthly"
	}
	req.Plan = canonicalPlan(req.Plan)
	plan, ok := Catalog[req.Plan]
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown or non-billable plan")
		return
	}
	orgID := orgOf(r)
	current, err := s.store.GetSubscriptionForOrg(r.Context(), orgID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.log.Error("checkout: subscription lookup", "org", orgID, "err", err)
		writeError(w, http.StatusInternalServerError, "subscription lookup failed")
		return
	}
	provider := s.cfg.ActiveProvider()
	// A second subscription would bill the org twice. Polar subscribers change
	// plan in the portal; only a Stripe-to-Stripe checkout keeps its old behavior.
	if (isLiveStatus(current.Status) || current.Status == "paused") &&
		(provider == store.ProviderPolar || current.Provider == store.ProviderPolar) {
		writeError(w, http.StatusConflict, "already subscribed; change or cancel the plan from the billing portal")
		return
	}
	org, err := s.store.GetOrg(r.Context(), orgID)
	if err != nil {
		s.log.Error("checkout: org lookup", "org", orgID, "err", err)
		writeError(w, http.StatusInternalServerError, "org lookup failed")
		return
	}
	trial := s.trialDays(org, current)
	if provider == store.ProviderPolar {
		s.polarCheckout(w, r, orgID, plan, req.Cadence, trial)
		return
	}

	priceID := s.cfg.PriceID(req.Plan, req.Cadence)
	if priceID == "" {
		writeError(w, http.StatusBadRequest, "no Stripe price configured for this plan/cadence")
		return
	}

	customerID, err := s.resolveCustomer(r.Context(), orgID)
	if err != nil {
		s.log.Error("checkout: resolve customer", "org", orgID, "err", err)
		writeError(w, http.StatusBadGateway, "could not create billing customer")
		return
	}

	sess, err := s.stripe.CreateCheckoutSession(r.Context(), stripe.CheckoutParams{
		CustomerID:      customerID,
		PriceID:         priceID,
		SuccessURL:      s.cfg.SuccessURL,
		CancelURL:       s.cfg.CancelURL,
		OrgID:           orgID,
		TrialDays:       trial,
		AllowPromoCodes: true,
		MeteredPrice:    req.Cadence == "metered" || plan.Metered(),
	})
	if err != nil {
		s.log.Error("checkout: create session", "org", orgID, "err", err)
		writeError(w, http.StatusBadGateway, "could not create checkout session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": sess.URL, "session_id": sess.ID})
}

// HandlePortal creates a customer-portal session with the provider that owns the
// caller's subscription (update card, cancel, download invoices).
//
//	POST /v1/billing/portal -> 200 {"url":"https://..."}
func (s *Service) HandlePortal(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.StripeEnabled() && !s.cfg.PolarEnabled() {
		writeError(w, http.StatusServiceUnavailable, ErrBillingDisabled.Error())
		return
	}
	orgID := orgOf(r)
	org, err := s.store.GetOrg(r.Context(), orgID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "org lookup failed")
		return
	}
	sub, err := s.store.GetSubscriptionForOrg(r.Context(), orgID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusInternalServerError, "subscription lookup failed")
		return
	}
	if sub.Provider == store.ProviderPolar {
		s.polarPortal(w, r, sub)
		return
	}
	if !s.cfg.StripeEnabled() || org.StripeCustomerID == "" {
		writeError(w, http.StatusBadRequest, "no subscription to manage yet")
		return
	}
	sess, err := s.stripe.CreatePortalSession(r.Context(), stripe.PortalParams{
		CustomerID: org.StripeCustomerID,
		ReturnURL:  s.cfg.PortalReturnURL,
	})
	if err != nil {
		s.log.Error("portal: create session", "org", orgID, "err", err)
		writeError(w, http.StatusBadGateway, "could not create portal session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": sess.URL})
}

// HandleSubscription returns the caller org's current subscription + plan, for
// the dashboard billing screen.
//
//	GET /v1/billing/subscription
func (s *Service) HandleSubscription(w http.ResponseWriter, r *http.Request) {
	orgID := orgOf(r)
	org, err := s.store.GetOrg(r.Context(), orgID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "org lookup failed")
		return
	}
	out := map[string]any{"plan": s.PlanOf(org), "billing_enabled": s.cfg.Enabled()}
	sub, err := s.store.GetSubscriptionForOrg(r.Context(), orgID)
	switch {
	case err == nil:
		out["subscription"] = sub
	case !errors.Is(err, store.ErrNotFound):
		s.log.Error("subscription lookup", "org", orgID, "err", err)
		writeError(w, http.StatusInternalServerError, "subscription lookup failed")
		return
	}
	// The free trial the next checkout would start with; 0 once it is used up.
	out["trial_days"] = s.trialDays(org, sub)
	writeJSON(w, http.StatusOK, out)
}
