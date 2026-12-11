-- +goose Up
-- A person signed in through an identity provider. Only the provider's reference and the name
-- to show are kept.
CREATE TABLE users (
    id           uuid PRIMARY KEY,
    issuer       text NOT NULL,
    subject      text NOT NULL,
    display_name text,
    created_at   timestamptz NOT NULL,
    UNIQUE (issuer, subject)
);

-- +goose Down
DROP TABLE users;
