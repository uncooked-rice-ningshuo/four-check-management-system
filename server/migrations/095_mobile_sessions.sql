-- Existing sessions were issued for the management web application.
ALTER TABLE login_sessions ADD COLUMN purpose varchar(16) NOT NULL DEFAULT 'WEB' CHECK (purpose IN ('WEB', 'MOBILE'));
ALTER TABLE login_sessions ADD CONSTRAINT login_sessions_identity_purpose_unique UNIQUE (id, account_id, purpose);
CREATE TABLE mobile_refresh_sessions (
    id uuid PRIMARY KEY,
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    token_hash varchar(64) NOT NULL UNIQUE,
    login_session_id uuid NOT NULL,
    purpose varchar(16) NOT NULL DEFAULT 'MOBILE' CHECK (purpose = 'MOBILE'),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    FOREIGN KEY (login_session_id, account_id, purpose) REFERENCES login_sessions(id, account_id, purpose)
);
CREATE INDEX idx_mobile_refresh_sessions_login_session ON mobile_refresh_sessions(login_session_id) WHERE revoked_at IS NULL;
CREATE INDEX idx_mobile_refresh_sessions_account ON mobile_refresh_sessions(account_id) WHERE revoked_at IS NULL;
