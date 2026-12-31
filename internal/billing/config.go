package billing

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/trqsh-uz/trqsh/internal/api/store"
)

// Config is the billing configuration (env-sourced). Quota enforcement works with
// a zero Config (no provider); only Checkout/Portal/webhooks need a provider's
// keys, and the metered-usage push needs Stripe's.
type Config struct {
	// Provider picks who handles NEW checkouts: "stripe" or "polar". Blank means
	// Stripe when it is configured, else Polar. Webhooks and the customer portal
	// keep working for both, so existing subscribers survive a switch.
	Provider string // TRQSH_BILLING_PROVIDER

	PolarAccessToken   string                  // TRQSH_POLAR_ACCESS_TOKEN (polar_oat_…)
	PolarWebhookSecret string                  // TRQSH_POLAR_WEBHOOK_SECRET (whsec_…)
	PolarServer        string                  // TRQSH_POLAR_SERVER: "production" (default) | "sandbox"
	PolarAPIVersion    string                  // TRQSH_POLAR_API_VERSION (blank = polar.DefaultAPIVersion)
	PolarProducts      map[string]PolarProduct // plan code -> Polar product IDs

	SecretKey     string // TRQSH_STRIPE_SECRET_KEY (sk_test_… / sk_live_…)
	WebhookSecret string // TRQSH_STRIPE_WEBHOOK_SECRET (whsec_…)

	// Prices maps plan code -> Stripe price IDs (overlaid onto the catalog).
	Prices map[string]StripePrices

	// Meter event names for the Billing Meters API (Pay-as-you-go / overage).
	MeterBandwidth string // TRQSH_STRIPE_METER_BANDWIDTH
	MeterRequests  string // TRQSH_STRIPE_METER_REQUESTS

	SuccessURL      string // TRQSH_BILLING_SUCCESS_URL
	CancelURL       string // TRQSH_BILLING_CANCEL_URL
	PortalReturnURL string // TRQSH_BILLING_PORTAL_RETURN_URL

	TrialDays        int           // TRQSH_BILLING_TRIAL_DAYS (first subscription of an org; 0 = none)
	DunningGrace     time.Duration // TRQSH_BILLING_DUNNING_GRACE (past_due -> no plan)
	WebhookTolerance time.Duration // signature timestamp tolerance
	MeteringInterval time.Duration // TRQSH_BILLING_METERING_INTERVAL (0 = off)
}

// PolarProduct holds the Polar product IDs that grant a plan. A Polar product has
// exactly one billing interval, so monthly and annual are separate products.
type PolarProduct struct {
	Monthly string
	Annual  string
}

// StripeEnabled reports whether the Stripe API can be called.
func (c Config) StripeEnabled() bool { return c.SecretKey != "" }

// PolarEnabled reports whether the Polar API can be called.
func (c Config) PolarEnabled() bool { return c.PolarAccessToken != "" }

// Enabled reports whether new checkouts are possible.
func (c Config) Enabled() bool { return c.ActiveProvider() != "" }

// SellsPlans reports whether this deployment is meant to charge for plans. A
// chosen provider with missing keys still counts, so a broken key never opens
// the service to everyone.
func (c Config) SellsPlans() bool {
	return c.Provider != "" || c.StripeEnabled() || c.PolarEnabled()
}

// ActiveProvider returns the provider for new checkouts, or "" when billing is
// off. An explicitly chosen provider without keys is off, never a silent
// fallback to the other one.
func (c Config) ActiveProvider() string {
	switch {
	case (c.Provider == "" || c.Provider == store.ProviderStripe) && c.StripeEnabled():
		return store.ProviderStripe
	case (c.Provider == "" || c.Provider == store.ProviderPolar) && c.PolarEnabled():
		return store.ProviderPolar
	}
	return ""
}

// PolarSandbox reports whether Polar calls go to the sandbox environment.
func (c Config) PolarSandbox() bool { return c.PolarServer == "sandbox" }

// ProductID resolves a plan+cadence to a configured Polar product ID.
func (c Config) ProductID(plan, cadence string) string {
	switch cadence {
	case "monthly":
		return c.PolarProducts[plan].Monthly
	case "annual":
		return c.PolarProducts[plan].Annual
	}
	return ""
}

// planForProductID translates a Polar product back into a plan code.
func (c Config) planForProductID(id string) (string, bool) {
	if id == "" {
		return "", false
	}
	for code, p := range c.PolarProducts {
		if p.Monthly == id || p.Annual == id {
			return code, true
		}
	}
	return "", false
}

// Problems lists misconfigurations worth logging at startup.
func (c Config) Problems() []string {
	var out []string
	if c.Provider != "" && c.ActiveProvider() == "" {
		out = append(out, "TRQSH_BILLING_PROVIDER must be stripe or polar, with that provider's key set; checkout is off")
	}
	if c.PolarEnabled() {
		if c.PolarServer != "production" && c.PolarServer != "sandbox" {
			out = append(out, "TRQSH_POLAR_SERVER must be production or sandbox; using production")
		}
		if c.PolarWebhookSecret == "" {
			out = append(out, "TRQSH_POLAR_WEBHOOK_SECRET is not set; paid Polar checkouts will not change plans")
		}
		if c.ActiveProvider() == store.ProviderPolar {
			for _, plan := range []string{PlanPro, PlanMax} {
				for _, cadence := range []string{"monthly", "annual"} {
					if c.ProductID(plan, cadence) == "" {
						out = append(out, "no Polar product configured for "+plan+" "+cadence)
					}
				}
			}
		}
	}
	return out
}

// WithAppURL points return URLs that are still at their localhost defaults at the
// real dashboard origin. Explicit TRQSH_BILLING_*_URL values are kept.
func (c Config) WithAppURL(appURL string) Config {
	appURL = strings.TrimRight(appURL, "/")
	if appURL == "" {
		return c
	}
	d := DefaultConfig()
	if c.SuccessURL == d.SuccessURL {
		c.SuccessURL = appURL + "/billing?status=success"
	}
	if c.CancelURL == d.CancelURL {
		c.CancelURL = appURL + "/billing?status=cancel"
	}
	if c.PortalReturnURL == d.PortalReturnURL {
		c.PortalReturnURL = appURL + "/billing"
	}
	return c
}

// PriceID resolves a plan+cadence to a configured Stripe price ID.
// cadence is "monthly" | "annual" | "metered".
func (c Config) PriceID(plan, cadence string) string {
	p, ok := c.Prices[plan]
	if !ok {
		return ""
	}
	switch cadence {
	case "annual":
		return p.Annual
	case "metered":
		return p.Metered
	default:
		return p.Monthly
	}
}

// MeterEventName maps an internal metric to its configured Stripe meter event.
func (c Config) MeterEventName(metric string) string {
	switch metric {
	case MetricBandwidth:
		return c.MeterBandwidth
	case MetricRequests:
		return c.MeterRequests
	default:
		return ""
	}
}

// DefaultConfig returns dev-friendly defaults (no provider).
func DefaultConfig() Config {
	return Config{
		Prices:           map[string]StripePrices{},
		PolarServer:      "production",
		SuccessURL:       "http://localhost:3000/billing?status=success",
		CancelURL:        "http://localhost:3000/billing?status=cancel",
		PortalReturnURL:  "http://localhost:3000/billing",
		TrialDays:        7,
		DunningGrace:     72 * time.Hour,
		WebhookTolerance: 5 * time.Minute,
	}
}

// LoadConfig overlays environment variables onto the defaults.
func LoadConfig() Config {
	c := DefaultConfig()
	env(&c.SecretKey, "TRQSH_STRIPE_SECRET_KEY")
	env(&c.WebhookSecret, "TRQSH_STRIPE_WEBHOOK_SECRET")
	env(&c.MeterBandwidth, "TRQSH_STRIPE_METER_BANDWIDTH")
	env(&c.MeterRequests, "TRQSH_STRIPE_METER_REQUESTS")
	env(&c.Provider, "TRQSH_BILLING_PROVIDER")
	c.Provider = strings.ToLower(c.Provider)
	env(&c.PolarAccessToken, "TRQSH_POLAR_ACCESS_TOKEN")
	env(&c.PolarWebhookSecret, "TRQSH_POLAR_WEBHOOK_SECRET")
	env(&c.PolarServer, "TRQSH_POLAR_SERVER")
	c.PolarServer = strings.ToLower(c.PolarServer)
	env(&c.PolarAPIVersion, "TRQSH_POLAR_API_VERSION")
	var pro, max PolarProduct
	env(&pro.Monthly, "TRQSH_POLAR_PRODUCT_PRO_MONTHLY")
	env(&pro.Annual, "TRQSH_POLAR_PRODUCT_PRO_ANNUAL")
	// The _TEAM_ names are from before the plan was called Max.
	env(&max.Monthly, "TRQSH_POLAR_PRODUCT_TEAM_MONTHLY")
	env(&max.Annual, "TRQSH_POLAR_PRODUCT_TEAM_ANNUAL")
	env(&max.Monthly, "TRQSH_POLAR_PRODUCT_MAX_MONTHLY")
	env(&max.Annual, "TRQSH_POLAR_PRODUCT_MAX_ANNUAL")
	c.PolarProducts = map[string]PolarProduct{PlanPro: pro, PlanMax: max}
	env(&c.SuccessURL, "TRQSH_BILLING_SUCCESS_URL")
	env(&c.CancelURL, "TRQSH_BILLING_CANCEL_URL")
	env(&c.PortalReturnURL, "TRQSH_BILLING_PORTAL_RETURN_URL")

	maxPrices := StripePrices{
		Monthly: os.Getenv("TRQSH_STRIPE_PRICE_TEAM_MONTHLY"),
		Annual:  os.Getenv("TRQSH_STRIPE_PRICE_TEAM_ANNUAL"),
	}
	env(&maxPrices.Monthly, "TRQSH_STRIPE_PRICE_MAX_MONTHLY")
	env(&maxPrices.Annual, "TRQSH_STRIPE_PRICE_MAX_ANNUAL")
	c.Prices = map[string]StripePrices{
		PlanPro: {
			Monthly: os.Getenv("TRQSH_STRIPE_PRICE_PRO_MONTHLY"),
			Annual:  os.Getenv("TRQSH_STRIPE_PRICE_PRO_ANNUAL"),
		},
		PlanMax: maxPrices,
		PlanPAYG: {
			Metered: os.Getenv("TRQSH_STRIPE_PRICE_PAYG_METERED"),
		},
	}
	if v := os.Getenv("TRQSH_BILLING_TRIAL_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			c.TrialDays = n
		}
	}
	if v := os.Getenv("TRQSH_BILLING_DUNNING_GRACE"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			c.DunningGrace = d
		}
	}
	if v := os.Getenv("TRQSH_BILLING_METERING_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			c.MeteringInterval = d
		}
	}
	return c
}

func env(dst *string, key string) {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		*dst = strings.TrimSpace(v)
	}
}
