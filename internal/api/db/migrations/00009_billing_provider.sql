-- +goose Up
-- +goose StatementBegin

-- Which billing provider owns a subscription ("stripe" or "polar"). The
-- stripe_subscription_id / stripe_customer_id columns predate Polar and hold the
-- owning provider's IDs.
ALTER TABLE subscriptions ADD COLUMN provider TEXT NOT NULL DEFAULT 'stripe';
-- Timestamp of the newest provider event applied to the row. Polar does not
-- guarantee delivery order, so an older event must not overwrite a newer one.
ALTER TABLE subscriptions ADD COLUMN provider_event_at TIMESTAMPTZ;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE subscriptions DROP COLUMN IF EXISTS provider_event_at;
ALTER TABLE subscriptions DROP COLUMN IF EXISTS provider;
-- +goose StatementEnd
