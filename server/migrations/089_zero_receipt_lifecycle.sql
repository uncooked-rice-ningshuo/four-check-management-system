ALTER TABLE department_submissions
    ADD COLUMN zero_receipt_state varchar(16) NOT NULL DEFAULT 'NONE'
        CHECK (zero_receipt_state IN ('NONE', 'ACTIVE', 'INVALIDATED')),
    ADD COLUMN zero_receipt_invalidated_at timestamptz,
    ADD COLUMN zero_receipt_invalidated_by_submission_id uuid REFERENCES department_submissions(id) ON DELETE RESTRICT;

UPDATE department_submissions SET zero_receipt_state='ACTIVE'
WHERE submission_kind='ZERO_RECORD' AND status='CONFIRMED';

-- Backfill historical record submissions after a confirmed zero receipt.
WITH later_submissions AS (
    SELECT zero.id AS zero_id, (array_agg(records.id ORDER BY records.submitted_at, records.id))[1] AS record_id,
        min(records.submitted_at) AS submitted_at
    FROM department_submissions zero
    JOIN department_submissions records ON records.semester_id=zero.semester_id AND records.week_id=zero.week_id
      AND records.department_id IS NOT DISTINCT FROM zero.department_id
      AND records.inspection_type_id=zero.inspection_type_id
      AND records.submission_kind='RECORDS' AND records.status IN ('PENDING_REVIEW','RETURNED','CONFIRMED')
      AND records.submitted_at > zero.submitted_at
    WHERE zero.submission_kind='ZERO_RECORD' AND zero.status IN ('PENDING_REVIEW','RETURNED','CONFIRMED')
    GROUP BY zero.id
)
UPDATE department_submissions zero SET zero_receipt_state='INVALIDATED',
    zero_receipt_invalidated_at=later_submissions.submitted_at,
    zero_receipt_invalidated_by_submission_id=later_submissions.record_id
FROM later_submissions WHERE zero.id=later_submissions.zero_id;

CREATE TABLE department_zero_receipt_events (
    id uuid PRIMARY KEY,
    zero_receipt_submission_id uuid NOT NULL REFERENCES department_submissions(id) ON DELETE RESTRICT,
    event_type varchar(24) NOT NULL CHECK (event_type IN ('INVALIDATED')),
    reason varchar(64) NOT NULL,
    triggered_by_submission_id uuid NOT NULL REFERENCES department_submissions(id) ON DELETE RESTRICT,
    actor_id uuid NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
    occurred_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (zero_receipt_submission_id, event_type)
);

INSERT INTO department_zero_receipt_events(id, zero_receipt_submission_id, event_type, reason, triggered_by_submission_id, actor_id, occurred_at)
SELECT gen_random_uuid(), zero.id, 'INVALIDATED', 'RECORDS_SUBMITTED', zero.zero_receipt_invalidated_by_submission_id,
    records.submitted_by, zero.zero_receipt_invalidated_at
FROM department_submissions zero JOIN department_submissions records ON records.id=zero.zero_receipt_invalidated_by_submission_id
WHERE zero.zero_receipt_state='INVALIDATED';
