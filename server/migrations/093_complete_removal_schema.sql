-- Early 5.2 development databases applied incomplete 091/092 snapshots.
-- Never invent a replay response for a historical idempotency key.
DO $repair$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_attribute
                   WHERE attrelid='student_removal_idempotency'::regclass
                     AND attname='result_json' AND NOT attisdropped) THEN
        IF EXISTS (SELECT 1 FROM student_removal_idempotency) THEN
            RAISE EXCEPTION 'Existing removal replay keys require verified historical responses';
        END IF;
        ALTER TABLE student_removal_idempotency ADD COLUMN result_json jsonb NOT NULL;
    END IF;

    CREATE TABLE IF NOT EXISTS student_removal_reviews (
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

    ALTER TABLE department_report_scopes ADD COLUMN IF NOT EXISTS can_publication boolean NOT NULL DEFAULT false, ADD COLUMN IF NOT EXISTS can_removal_handle boolean NOT NULL DEFAULT false;
    ALTER TABLE department_report_role_defaults ADD COLUMN IF NOT EXISTS can_publication boolean NOT NULL DEFAULT false, ADD COLUMN IF NOT EXISTS can_removal_handle boolean NOT NULL DEFAULT false;

    IF to_regprocedure('refresh_removal_publication()') IS NULL THEN
        CREATE FUNCTION refresh_removal_publication() RETURNS trigger LANGUAGE plpgsql AS $$
        BEGIN
            UPDATE student_removal_applications AS a
               SET status='PUBLISHED', row_version=row_version+1, updated_at=now()
             WHERE a.report_id=NEW.report_id AND a.status='APPLIED'
               AND EXISTS (
                  SELECT 1 FROM weekly_report_versions AS v
                  CROSS JOIN LATERAL jsonb_array_elements(v.content_json->'corrections') AS item
                  WHERE v.id=NEW.report_version_id AND v.report_id=NEW.report_id
                    AND item->>'applicationId'=a.id::text
               );
            RETURN NEW;
        END;
        $$;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_trigger
                   WHERE tgrelid='weekly_report_publications'::regclass
                     AND tgname='removal_publication_updated' AND NOT tgisinternal) THEN
        CREATE TRIGGER removal_publication_updated
        AFTER INSERT OR UPDATE OF report_version_id ON weekly_report_publications
        FOR EACH ROW EXECUTE FUNCTION refresh_removal_publication();
    END IF;
END;
$repair$;
