-- +goose Up
-- +goose StatementBegin

-- The Team plan is now called Max.
UPDATE orgs SET plan = 'max' WHERE plan = 'team';
UPDATE subscriptions SET plan = 'max' WHERE plan = 'team';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
UPDATE subscriptions SET plan = 'team' WHERE plan = 'max';
UPDATE orgs SET plan = 'team' WHERE plan = 'max';
-- +goose StatementEnd
