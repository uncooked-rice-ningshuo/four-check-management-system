-- Student principals are separate from staff accounts and cannot inherit their sessions.
CREATE TABLE student_accounts (
    id uuid PRIMARY KEY,
    student_id uuid NOT NULL UNIQUE REFERENCES students(id),
    password_hash varchar(255) NOT NULL,
    status varchar(24) NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'DISABLED')),
    must_change_password boolean NOT NULL DEFAULT false,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    activated_at timestamptz NOT NULL DEFAULT now(),
    last_login_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Each refresh credential belongs exclusively to a student principal.
CREATE TABLE student_sessions (
    id uuid PRIMARY KEY,
    student_account_id uuid NOT NULL REFERENCES student_accounts(id),
    token_hash char(64) NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_student_sessions_account_active ON student_sessions(student_account_id, expires_at) WHERE revoked_at IS NULL;

-- Consumed refresh hashes remain only to identify the session for a racing logout;
-- they are never accepted for refresh again.
CREATE TABLE student_refresh_history (
    token_hash char(64) PRIMARY KEY,
    session_id uuid NOT NULL REFERENCES student_sessions(id),
    expires_at timestamptz NOT NULL
);
CREATE INDEX idx_student_refresh_history_expiry ON student_refresh_history(expires_at);

-- Student events must not impersonate a staff account in the append-only audit log.
ALTER TABLE audit_logs ADD COLUMN student_actor_id uuid REFERENCES student_accounts(id);
ALTER TABLE audit_logs ADD CONSTRAINT audit_logs_one_actor CHECK (actor_id IS NULL OR student_actor_id IS NULL);
CREATE INDEX idx_audit_logs_student_actor ON audit_logs(student_actor_id, created_at DESC) WHERE student_actor_id IS NOT NULL;

-- Loss of roster eligibility permanently revokes sessions, even if eligibility
-- is later restored. This runs in the same transaction as the roster update.
CREATE FUNCTION revoke_student_sessions_on_ineligibility() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (OLD.enabled AND OLD.enrollment_status = 'ENROLLED')
       AND (NOT NEW.enabled OR NEW.enrollment_status <> 'ENROLLED') THEN
        UPDATE student_sessions SET revoked_at = now()
        WHERE student_account_id IN (SELECT id FROM student_accounts WHERE student_id = NEW.id)
          AND revoked_at IS NULL;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER student_eligibility_revoke_sessions
AFTER UPDATE OF enabled, enrollment_status ON students
FOR EACH ROW EXECUTE FUNCTION revoke_student_sessions_on_ineligibility();
