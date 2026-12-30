package billing

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/trqsh-uz/trqsh/internal/api/store"
	"github.com/trqsh-uz/trqsh/internal/billing/polar"
)

// isLiveStatus reports whether a subscription in this status still entitles the
// org to its plan. past_due counts: the plan is kept while the provider retries
// the payment, and the provider's final event ends it.
func isLiveStatus(status string) bool {
	switch status {
	case "active", "trialing", "past_due":
		return true
	}
	return false
}

// polarCheckout answers HandleCheckout through Polar. current is the org's last
// known subscription (zero if it never had one).
func (s *Service) polarCheckout(w http.ResponseWriter, r *http.Request, orgID string, plan Plan, cadence string, current store.Subscription) {
	productID := s.cfg.ProductID(plan.Code, cadence)
	if productID == "" {
		writeError(w, http.StatusBadRequest, "no Polar product configured for this plan/cadence")
		return
	}
	if s.polar == nil {
		writeError(w, http.StatusServiceUnavailable, ErrBillingDisabled.Error())
		return
	}
	email, name := s.ownerContact(r.Context(), orgID)
	p := polar.CheckoutParams{
		ProductID:          productID,
		ExternalCustomerID: orgID,
		CustomerEmail:      email,
		CustomerName:       name,
		SuccessURL:         s.cfg.SuccessURL,
		ReturnURL:          s.cfg.CancelURL,
		Metadata:           map[string]string{"org_id": orgID},
	}
	switch current.Status {
	case "", "incomplete", "incomplete_expired":
		if plan.Code == PlanPro {
			p.TrialDays = s.cfg.TrialDays
		}
	default:
		p.DisableTrial = true // one trial per org, not one per resubscription
	}
	co, err := s.polar.CreateCheckout(r.Context(), p)
	if err != nil {
		s.log.Error("checkout: create Polar session", "org", orgID, "err", err)
		writeError(w, http.StatusBadGateway, "could not create checkout session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": co.URL, "session_id": co.ID})
}

// polarPortal answers HandlePortal for a Polar subscription.
func (s *Service) polarPortal(w http.ResponseWriter, r *http.Request, sub store.Subscription) {
	if !s.cfg.PolarEnabled() || s.polar == nil {
		writeError(w, http.StatusServiceUnavailable, ErrBillingDisabled.Error())
		return
	}
	url, err := s.polar.CreateCustomerSession(r.Context(), polar.CustomerSessionParams{
		CustomerID:         sub.StripeCustomerID,
		ExternalCustomerID: sub.OrgID,
		ReturnURL:          s.cfg.PortalReturnURL,
	})
	if err != nil {
		s.log.Error("portal: create Polar session", "org", sub.OrgID, "err", err)
		writeError(w, http.StatusBadGateway, "could not create portal session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": url})
}

// HandlePolarWebhook is the Polar webhook endpoint (public, but
// signature-verified). It is the source of truth for Polar subscriptions.
//
//	POST /v1/billing/webhooks/polar
//
// Polar disables an endpoint after 10 events in a row fail, so events that are
// simply not ours are acknowledged; only failures worth a retry return 5xx.
func (s *Service) HandlePolarWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "read body")
		return
	}
	if s.cfg.PolarWebhookSecret == "" {
		// Refuse to process unverifiable events rather than trusting them.
		writeError(w, http.StatusServiceUnavailable, "webhook secret not configured")
		return
	}
	if err := polar.VerifySignature(body, r.Header, s.cfg.PolarWebhookSecret, s.cfg.WebhookTolerance); err != nil {
		s.log.Warn("polar webhook: signature verification failed", "err", err)
		writeError(w, http.StatusBadRequest, "invalid signature")
		return
	}
	event, err := polar.ParseEvent(body)
	if err != nil || event.Type == "" || event.Timestamp.IsZero() {
		writeError(w, http.StatusBadRequest, "invalid event")
		return
	}
	// Signed, and identical on every retry and redelivery of the same event.
	eventID := r.Header.Get("webhook-id")

	first := false
	err = s.store.BillingTransaction(r.Context(), func(tx store.Store) error {
		var err error
		first, err = tx.MarkEventProcessed(r.Context(), "polar:"+eventID, event.Type)
		if err != nil || !first {
			return err
		}
		if !strings.HasPrefix(event.Type, "subscription.") {
			return nil // orders, customers, …: nothing here changes a plan
		}
		worker := *s
		worker.store = tx
		return worker.onPolarSubscription(r.Context(), event)
	})
	if err != nil {
		// The transaction rolled back, so Polar's retry (or a manual redelivery
		// from its dashboard) is processed again.
		s.log.Error("polar webhook: handler failed", "type", sanitizeLog(event.Type), "event", sanitizeLog(eventID), "err", err)
		writeError(w, http.StatusInternalServerError, "handler error")
		return
	}
	if !first {
		writeJSON(w, http.StatusOK, map[string]string{"status": "duplicate_ignored"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// onPolarSubscription applies a subscription.* event. Every such event carries
// the whole subscription, so one state-based handler serves them all: mirror the
// subscription, then derive orgs.plan from its status.
//
// Ended subscriptions stay in the table as "canceled". The row remembers when it
// ended, which is what stops an older "active" event, delivered late, from
// handing the plan back.
func (s *Service) onPolarSubscription(ctx context.Context, e polar.Event) error {
	sub, err := e.Subscription()
	if err != nil {
		return err
	}
	if sub.ID == "" {
		return errors.New("subscription event without an id")
	}
	log := s.log.With("type", sanitizeLog(e.Type), "subscription", sanitizeLog(sub.ID))

	// metadata.org_id is set by our checkout; the external customer ID is the same
	// org for a subscription started elsewhere (e.g. from the Polar dashboard).
	orgID := sub.OrgID()
	ours := orgID != ""
	if !ours {
		orgID = sub.Customer.ExternalID
	}
	if orgID == "" {
		log.Warn("polar webhook: subscription has no org; ignored")
		return nil
	}
	if _, err := s.store.GetOrg(ctx, orgID); errors.Is(err, store.ErrNotFound) {
		log.Warn("polar webhook: org does not exist; ignored", "org", sanitizeLog(orgID))
		return nil
	} else if err != nil {
		return err
	}

	cur, err := s.store.GetSubscriptionForOrg(ctx, orgID)
	found := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	eventAt := e.Timestamp.UTC().Truncate(time.Microsecond) // Postgres precision
	if found && cur.Provider == store.ProviderPolar && eventAt.Before(cur.ProviderEventAt) {
		log.Info("polar webhook: older than the applied state; ignored", "org", orgID)
		return nil
	}

	status := sub.Status
	if e.Type == "subscription.revoked" && isLiveStatus(status) {
		status = "canceled" // revoked always ends access, whatever the status says
	}
	live := isLiveStatus(status)
	same := found && cur.Provider == store.ProviderPolar && cur.StripeSubID == sub.ID
	wasLive := found && isLiveStatus(cur.Status)
	if wasLive && !same {
		if !live {
			return nil // some other subscription ended; the live one keeps the plan
		}
		log.Warn("polar webhook: org has two live subscriptions; using the latest", "org", orgID, "previous", cur.StripeSubID)
	}

	plan, known := s.cfg.planForProductID(sub.ProductID)
	if !known {
		if live && ours {
			// Someone paid for a product we can't map. Fail loudly: once the env var
			// is fixed, the retry applies the plan.
			return fmt.Errorf("polar product %s is not mapped to a plan (TRQSH_POLAR_PRODUCT_*)", sanitizeLog(sub.ProductID))
		}
		if !same {
			return nil // another product sold from the same Polar account
		}
		plan = cur.Plan
	}

	rec := store.Subscription{
		OrgID:             orgID,
		Provider:          store.ProviderPolar,
		StripeSubID:       sub.ID,
		StripeCustomerID:  sub.CustomerID,
		Plan:              plan,
		Status:            status,
		CancelAtPeriodEnd: sub.CancelAtPeriodEnd,
		ProviderEventAt:   eventAt,
	}
	if sub.CurrentPeriodEnd != nil {
		rec.CurrentPeriodEnd = *sub.CurrentPeriodEnd
	}
	if _, err := s.store.UpsertSubscription(ctx, rec); err != nil {
		return err
	}
	switch {
	case status == "active" || status == "trialing":
		return s.store.UpdateOrgPlan(ctx, orgID, plan)
	case !live && same && wasLive:
		// Only the end of a subscription that granted the plan takes it away, so an
		// abandoned checkout can't cancel a plan an admin granted by hand.
		return s.store.UpdateOrgPlan(ctx, orgID, PlanFree)
	}
	return nil // past_due keeps the plan while Polar retries the payment
}
