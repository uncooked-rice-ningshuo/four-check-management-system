-- Pick the most recent finalized version per week even while a correction is still a draft.
WITH terms AS (
 SELECT s.id,s.name,y.name AS year,s.start_date,y.id AS year_id
 FROM semesters s JOIN academic_years y ON y.id=s.academic_year_id
), selected AS (
 SELECT * FROM terms WHERE id=nullif($1,'')::uuid
), finals AS (
 SELECT DISTINCT ON (w.id) v.id,v.version_no,k.week_no,v.content_json
 FROM weekly_reports w JOIN selected s ON w.semester_id=s.id
 JOIN semester_weeks k ON k.id=w.week_id
 JOIN weekly_report_versions v ON v.report_id=w.id
 JOIN weekly_report_reviews r ON r.report_version_id=v.id AND r.action='FINALIZED'
 ORDER BY w.id,v.version_no DESC
), class_snapshots AS (
 SELECT f.id,c->>'classId' AS class_id,c->>'majorName' AS major,c->>'className' AS class_name,c->>'grade' AS grade
 FROM finals f CROSS JOIN LATERAL jsonb_array_elements(f.content_json->'indicators'->'inputs'->'classes') c
), facts AS (
 SELECT f.id AS report_version_id,f.week_no,f.version_no,rec.included_data_json AS d,rec.source_submission_id,rec.source_revision_no,rec.inspection_record_id
 FROM finals f JOIN weekly_report_version_records rec ON rec.report_version_id=f.id
 WHERE rec.included_data_json->>'typeCode' NOT IN ('CLASSROOM_HYGIENE','DORMITORY_HYGIENE','PUBLIC_DORMITORY_HYGIENE')
 OR rec.included_data_json->'details'->>'result'='UNQUALIFIED'
), attributed AS (
 -- Collective findings identify students through immutable submission and report snapshots only.
 -- Never fall back to mutable live master data (students/classes/grades/majors) so later
 -- major edits or student transfers cannot rewrite finalized historical results.
 SELECT f.*,d->>'studentNumber' AS student_number,d->>'studentName' AS student_name,
  nullif(d->>'classId','') AS raw_class_id,nullif(d->>'className','') AS raw_class_name,nullif(d->>'grade','') AS raw_grade
 FROM facts f WHERE nullif(d->>'studentNumber','') IS NOT NULL
 UNION ALL
 SELECT f.*,person->>'studentNumber',person->>'label',
  coalesce(
   nullif(person->>'classId',''),
   irs.class_id::text,
   CASE WHEN jsonb_typeof(snap->'responsibleClasses')='array' AND jsonb_array_length(snap->'responsibleClasses')=1
    THEN nullif(snap->'responsibleClasses'->0->>'id','') END,
   nullif(f.d->>'classId','')
  ),
  coalesce(
   nullif(person->>'className',''),
   nullif(rc_snap.label,''),
   nullif(irc.class_name_snapshot,''),
   nullif(f.d->>'className','')
  ),
  coalesce(
   nullif(person->>'grade',''),
   nullif(rc_snap.grade,''),
   nullif(irc.grade_snapshot,''),
   nullif(f.d->>'grade','')
  )
 FROM facts f
 JOIN department_submission_revisions rev ON rev.submission_id=f.source_submission_id AND rev.revision_no=f.source_revision_no
 CROSS JOIN LATERAL jsonb_array_elements(rev.records_snapshot) snap
 CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(snap->'responsibleStudents')='array' THEN snap->'responsibleStudents' ELSE '[]'::jsonb END) person
 LEFT JOIN inspection_responsibility_students irs ON irs.record_id=f.inspection_record_id AND irs.student_id::text=person->>'id'
 LEFT JOIN inspection_responsibility_classes irc ON irc.record_id=irs.record_id AND irc.class_id=irs.class_id
 LEFT JOIN LATERAL (
  SELECT rc->>'label' AS label, rc->>'grade' AS grade
  FROM jsonb_array_elements(CASE WHEN jsonb_typeof(snap->'responsibleClasses')='array' THEN snap->'responsibleClasses' ELSE '[]'::jsonb END) rc
  WHERE rc->>'id'=coalesce(
   nullif(person->>'classId',''),
   irs.class_id::text,
   CASE WHEN jsonb_typeof(snap->'responsibleClasses')='array' AND jsonb_array_length(snap->'responsibleClasses')=1
    THEN nullif(snap->'responsibleClasses'->0->>'id','') END,
   nullif(f.d->>'classId','')
  )
  LIMIT 1
 ) rc_snap ON TRUE
 WHERE (f.d->>'typeCode' NOT IN ('ATTENDANCE_RATE','MORNING_ATTENDANCE','EVENING_SELF_STUDY','LATE_RETURN') OR NOT (f.d ? 'responsibleStudents') OR EXISTS (
 SELECT 1 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(f.d->'responsibleStudents')='array' THEN f.d->'responsibleStudents' ELSE '[]'::jsonb END) current_person
 WHERE current_person->>'id'=person->>'id'))
 AND nullif(f.d->>'studentNumber','') IS NULL AND snap->'record'->>'id'=f.inspection_record_id::text AND nullif(person->>'studentNumber','') IS NOT NULL
), amounts AS (
 SELECT coalesce(cs.major,'') AS major,a.student_number AS number,a.student_name AS name,
 coalesce(a.raw_class_name,nullif(cs.class_name,''),'') AS class,
 coalesce(a.raw_grade,nullif(cs.grade,''),'') AS grade,
 coalesce(a.raw_class_id,'') AS class_id,
 a.d->>'typeCode' AS code,a.week_no,a.version_no,a.d->'details'->>'date' AS date,a.inspection_record_id,
 CASE WHEN a.d->>'typeCode'='ATTENDANCE_RATE' THEN (a.d->'details'->>'penaltyHours')::numeric
 WHEN a.d->>'typeCode' IN ('EVENING_SELF_STUDY','UNATTENDED_CLASSROOM') THEN (a.d->'details'->>'penaltyCount')::numeric WHEN a.d->>'typeCode'='MORNING_ATTENDANCE' THEN (a.d->'details'->>'absenceCount')::numeric ELSE 1 END AS amount
 FROM attributed a
 LEFT JOIN class_snapshots cs ON cs.id=a.report_version_id AND cs.class_id=a.raw_class_id
)
