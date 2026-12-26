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
 -- Collective findings identify students through the immutable submission revision.
 SELECT f.*,NULL::text AS student_id,d->>'studentNumber' AS student_number,d->>'studentName' AS student_name,
  nullif(d->>'classId','') AS raw_class_id,nullif(d->>'className','') AS raw_class_name,nullif(d->>'grade','') AS raw_grade
 FROM facts f WHERE nullif(d->>'studentNumber','') IS NOT NULL
 UNION ALL
 SELECT f.*,nullif(person->>'id',''),person->>'studentNumber',person->>'label',
  coalesce(nullif(person->>'classId',''),irs.class_id::text,nullif(f.d->>'classId','')),
  coalesce(nullif(person->>'className',''),nullif(irc.class_name_snapshot,''),nullif(f.d->>'className','')),
  coalesce(nullif(person->>'grade',''),nullif(irc.grade_snapshot,''),nullif(f.d->>'grade',''))
 FROM facts f
 JOIN department_submission_revisions rev ON rev.submission_id=f.source_submission_id AND rev.revision_no=f.source_revision_no
 CROSS JOIN LATERAL jsonb_array_elements(rev.records_snapshot) snap
 CROSS JOIN LATERAL jsonb_array_elements(snap->'responsibleStudents') person
 LEFT JOIN inspection_responsibility_students irs ON irs.record_id=f.inspection_record_id AND irs.student_id::text=person->>'id'
 LEFT JOIN inspection_responsibility_classes irc ON irc.record_id=irs.record_id AND irc.class_id=irs.class_id
 WHERE (f.d->>'typeCode' NOT IN ('ATTENDANCE_RATE','MORNING_ATTENDANCE','EVENING_SELF_STUDY','LATE_RETURN') OR NOT (f.d ? 'responsibleStudents') OR EXISTS (
 SELECT 1 FROM jsonb_array_elements(f.d->'responsibleStudents') current_person
 WHERE current_person->>'id'=person->>'id'))
 AND nullif(f.d->>'studentNumber','') IS NULL AND snap->'record'->>'id'=f.inspection_record_id::text AND nullif(person->>'studentNumber','') IS NOT NULL
), amounts AS (
 SELECT coalesce(nullif(cs.major,''),mj.name,'') AS major,a.student_number AS number,a.student_name AS name,
 coalesce(a.raw_class_name,nullif(cs.class_name,''),cl.name,'') AS class,
 coalesce(a.raw_grade,nullif(cs.grade,''),gr.name,'') AS grade,
 coalesce(a.raw_class_id,st.class_id::text,'') AS class_id,
 a.d->>'typeCode' AS code,a.week_no,a.version_no,a.d->'details'->>'date' AS date,a.inspection_record_id,
 CASE WHEN a.d->>'typeCode'='ATTENDANCE_RATE' THEN (a.d->'details'->>'penaltyHours')::numeric
 WHEN a.d->>'typeCode' IN ('EVENING_SELF_STUDY','UNATTENDED_CLASSROOM') THEN (a.d->'details'->>'penaltyCount')::numeric WHEN a.d->>'typeCode'='MORNING_ATTENDANCE' THEN (a.d->'details'->>'absenceCount')::numeric ELSE 1 END AS amount
 FROM attributed a
 LEFT JOIN LATERAL (
  SELECT s.class_id,s.grade_id,s.major_id FROM students s
  WHERE (a.student_id IS NOT NULL AND s.id::text=a.student_id) OR s.student_no=a.student_number
  ORDER BY (a.student_id IS NOT NULL AND s.id::text=a.student_id) DESC LIMIT 1
 ) st ON a.raw_class_id IS NULL OR a.raw_class_name IS NULL OR a.raw_grade IS NULL
 LEFT JOIN class_snapshots cs ON cs.id=a.report_version_id AND cs.class_id=coalesce(a.raw_class_id,st.class_id::text)
 LEFT JOIN classes cl ON cl.id::text=coalesce(a.raw_class_id,st.class_id::text)
 LEFT JOIN grades gr ON gr.id=coalesce(cl.grade_id,st.grade_id)
 LEFT JOIN majors mj ON mj.id=coalesce(cl.major_id,st.major_id)
)
