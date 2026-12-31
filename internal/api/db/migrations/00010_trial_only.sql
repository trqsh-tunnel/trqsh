-- +goose Up
-- +goose StatementBegin

-- The Free plan is gone. Accounts that were on it, or whose plan had lapsed back
-- to it, get Pro for 7 days from this migration; after that they need a plan.
UPDATE orgs SET plan = 'pro', plan_expires_at = now() + interval '7 days'
 WHERE plan NOT IN ('pro', 'team', 'payg') OR plan_expires_at < now();
-- New orgs have no plan until their first checkout.
ALTER TABLE orgs ALTER COLUMN plan SET DEFAULT 'none';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE orgs ALTER COLUMN plan SET DEFAULT 'free';
UPDATE orgs SET plan = 'free' WHERE plan = 'none';
-- +goose StatementEnd
