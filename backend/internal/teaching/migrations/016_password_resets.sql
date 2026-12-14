-- One outstanding temporary password per account. Never store the secret here.
CREATE TABLE account_password_resets (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES users(id),
    actor_id bigint REFERENCES users(id), -- NULL identifies controller recovery
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL DEFAULT (now() + interval '24 hours'),
    ended_at timestamptz,
    CHECK (actor_id IS NULL OR actor_id <> user_id)
);
CREATE UNIQUE INDEX one_pending_reset ON account_password_resets(user_id) WHERE ended_at IS NULL;
