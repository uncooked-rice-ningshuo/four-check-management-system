CREATE TABLE report_correction_requests (
    report_id uuid NOT NULL REFERENCES weekly_reports(id),
    actor_id uuid NOT NULL REFERENCES accounts(id),
    request_id uuid NOT NULL,
    request_hash bytea NOT NULL,
    result_json jsonb NOT NULL,
    PRIMARY KEY (report_id, actor_id, request_id)
);
