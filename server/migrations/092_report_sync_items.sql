-- Changes belong to a weekly report, not to a browser or an editor.
CREATE TABLE report_sync_items (
 id uuid PRIMARY KEY,
 report_id uuid NOT NULL REFERENCES weekly_reports(id),
 record_id uuid NOT NULL REFERENCES inspection_records(id),
 actor_id uuid NOT NULL REFERENCES accounts(id),
 base_version_id uuid NOT NULL,
 changes jsonb NOT NULL CHECK (jsonb_typeof(changes)='array' AND jsonb_array_length(changes)>0),
 reason text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 synced_version_id uuid,
 cancelled_at timestamptz,
 FOREIGN KEY(base_version_id,report_id) REFERENCES weekly_report_versions(id,report_id),
 FOREIGN KEY(synced_version_id,report_id) REFERENCES weekly_report_versions(id,report_id),
 CHECK(cancelled_at IS NULL OR synced_version_id IS NULL)
);
CREATE UNIQUE INDEX report_sync_active ON report_sync_items(report_id,record_id)
 WHERE synced_version_id IS NULL AND cancelled_at IS NULL;

-- Publication and finalization update the same pointer. A descendant version
-- must actually contain the correction before the student sees it as public.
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
CREATE TRIGGER removal_publication_updated
AFTER INSERT OR UPDATE OF report_version_id ON weekly_report_publications
FOR EACH ROW EXECUTE FUNCTION refresh_removal_publication();
