-- The pointer changes only when publication succeeds; historical versions stay immutable.
CREATE TABLE weekly_report_publications (
    report_id uuid PRIMARY KEY REFERENCES weekly_reports(id),
    report_version_id uuid NOT NULL,
    published_by uuid NOT NULL REFERENCES accounts(id),
    published_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (report_version_id, report_id) REFERENCES weekly_report_versions(id, report_id)
);

-- A stable source responsibility item may have only one application per student.
CREATE TABLE student_removal_applications (
    id uuid PRIMARY KEY,
    report_id uuid NOT NULL REFERENCES weekly_reports(id),
    inspection_record_id uuid NOT NULL REFERENCES inspection_records(id),
    student_id uuid NOT NULL REFERENCES students(id),
    status varchar(16) NOT NULL CHECK (status IN ('PENDING','APPROVED','REJECTED','WITHDRAWN','APPLIED','PUBLISHED')),
    submission_version integer NOT NULL CHECK (submission_version > 0),
    row_version integer NOT NULL DEFAULT 1 CHECK (row_version > 0),
    applied_version_id uuid,
    student_message text NOT NULL DEFAULT '',
    approved_periods jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(approved_periods) = 'array'),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (report_id, inspection_record_id, student_id),
    UNIQUE (id, report_id),
    UNIQUE (id, student_id),
    FOREIGN KEY (applied_version_id, report_id) REFERENCES weekly_report_versions(id, report_id)
);
CREATE INDEX idx_student_removal_report_status ON student_removal_applications(report_id, status);
CREATE INDEX idx_student_removal_student ON student_removal_applications(student_id, updated_at DESC);

CREATE TABLE student_removal_submissions (
    application_id uuid NOT NULL,
    version integer NOT NULL CHECK (version > 0),
    report_id uuid NOT NULL REFERENCES weekly_reports(id),
    publication_version_id uuid NOT NULL,
    description text NOT NULL CHECK (length(trim(description)) > 0),
    periods jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(periods) = 'array'),
    submitted_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (application_id, version),
    FOREIGN KEY (application_id, report_id) REFERENCES student_removal_applications(id, report_id),
    FOREIGN KEY (publication_version_id, report_id) REFERENCES weekly_report_versions(id, report_id)
);

-- Stored object identifiers are never exposed to clients. Each access must
-- reauthorize the owning student or a staff member with handling permission.
CREATE TABLE student_removal_attachments (
    id uuid PRIMARY KEY,
    student_id uuid NOT NULL REFERENCES students(id),
    object_key text NOT NULL UNIQUE,
    content_type varchar(32) NOT NULL CHECK (content_type IN ('image/jpeg','image/png','image/webp')),
    size_bytes integer NOT NULL CHECK (size_bytes > 0 AND size_bytes <= 5242880),
    application_id uuid,
    submission_version integer,
    created_at timestamptz NOT NULL DEFAULT now(),
    expired_at timestamptz,
    CHECK ((application_id IS NULL) = (submission_version IS NULL)),
    FOREIGN KEY (application_id, submission_version) REFERENCES student_removal_submissions(application_id, version),
    FOREIGN KEY (application_id, student_id) REFERENCES student_removal_applications(id, student_id)
);
CREATE INDEX idx_student_removal_attachments_submission ON student_removal_attachments(application_id, submission_version);

CREATE TABLE student_removal_idempotency (
    student_id uuid NOT NULL REFERENCES students(id),
    key varchar(128) NOT NULL CHECK (length(trim(key)) > 0),
    fingerprint char(64) NOT NULL,
    result_json jsonb NOT NULL,
    application_id uuid NOT NULL REFERENCES student_removal_applications(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY(student_id, key)
);

CREATE TABLE student_removal_reviews (
    id uuid PRIMARY KEY,
    application_id uuid NOT NULL,
    submission_version integer NOT NULL,
    actor_id uuid NOT NULL REFERENCES accounts(id),
    action varchar(16) NOT NULL CHECK (action IN ('APPROVE','REJECT')),
    reason text NOT NULL CHECK (length(trim(reason)) > 0),
    student_message text NOT NULL DEFAULT '',
    approved_periods jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(approved_periods) = 'array'),
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (application_id,submission_version) REFERENCES student_removal_submissions(application_id,version)
);

ALTER TABLE department_report_scopes ADD COLUMN can_publication boolean NOT NULL DEFAULT false, ADD COLUMN can_removal_handle boolean NOT NULL DEFAULT false;
ALTER TABLE department_report_role_defaults ADD COLUMN can_publication boolean NOT NULL DEFAULT false, ADD COLUMN can_removal_handle boolean NOT NULL DEFAULT false;
