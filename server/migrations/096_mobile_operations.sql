-- Operations survive logout and credential rotation. Never persist the request body.
CREATE TABLE mobile_operations (
    actor_id uuid NOT NULL REFERENCES accounts(id),
    operation_key uuid NOT NULL,
    operation text NOT NULL CHECK (operation IN ('CREATE','UPDATE','SUBMIT','RESUBMIT')),
    fingerprint bytea NOT NULL CHECK (octet_length(fingerprint) = 32),
    outcome text NOT NULL CHECK (outcome IN ('APPLIED','NOT_APPLIED')),
    resource_id uuid,
    row_version integer,
    revision_no integer,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (actor_id, operation_key),
    CHECK (CASE WHEN outcome = 'NOT_APPLIED' THEN
        resource_id IS NULL AND row_version IS NULL AND revision_no IS NULL
    ELSE resource_id IS NOT NULL AND row_version IS NOT NULL AND row_version > 0 AND
        CASE WHEN operation IN ('SUBMIT','RESUBMIT') THEN revision_no IS NOT NULL AND revision_no > 0
             ELSE revision_no IS NULL END
    END)
);
CREATE INDEX mobile_resolve_quota ON mobile_operations(actor_id,created_at) WHERE outcome='NOT_APPLIED';
