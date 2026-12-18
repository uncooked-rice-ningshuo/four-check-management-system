-- 合并灰度版卫生去重迁移，兼容已应用原 090/091 的数据库。
ALTER TABLE inspection_records DROP CONSTRAINT IF EXISTS inspection_records_dedup_policy_check;
ALTER TABLE inspection_records ADD CONSTRAINT inspection_records_dedup_policy_check
    CHECK (dedup_policy IN (0, 1, 2, 3, 4));

CREATE OR REPLACE FUNCTION check_inspection_record_shape() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE type_code text;
BEGIN
    SELECT code INTO type_code FROM inspection_types WHERE id = NEW.inspection_type_id;
    NEW.dedup_policy := CASE type_code
        WHEN 'ATTENDANCE_RATE' THEN 1
        WHEN 'MORNING_ATTENDANCE' THEN 2
        WHEN 'LATE_RETURN' THEN 2
        WHEN 'EVENING_SELF_STUDY' THEN 2
        WHEN 'DORMITORY_HYGIENE' THEN 4
        WHEN 'CLASSROOM_HYGIENE' THEN 4
        WHEN 'PUBLIC_DORMITORY_HYGIENE' THEN 4
        ELSE 0
    END;
    NEW.dedup_date := COALESCE(NEW.inspection_date, (NEW.occurred_at AT TIME ZONE 'Asia/Shanghai')::date);
    IF NEW.dedup_policy IN (1, 2) THEN
        NEW.dedup_class_id := NEW.class_id;
        NEW.dedup_student_id := NEW.student_id;
    END IF;
    -- policy = 4 的唯一身份包含责任人，缺失责任人会让唯一索引失效（NULL 互不冲突），
    -- 因此这里失败关闭，而不是静默写入一条无法去重的记录。
    IF NEW.dedup_policy = 4 AND NEW.dedup_student_id IS NULL THEN
        RAISE EXCEPTION 'daily hygiene requires one responsible student' USING ERRCODE='23514';
    END IF;

    IF type_code = 'MORNING_ATTENDANCE' AND (NEW.occurrence_kind <> 'DATE' OR NEW.violation_count <> 1) THEN
        RAISE EXCEPTION 'morning inspection requires one daily event' USING ERRCODE='23514';
    END IF;
    IF type_code IN ('ATTENDANCE_RATE','UNATTENDED_CLASSROOM')
       AND (NEW.occurrence_kind <> 'TIME' OR NEW.violation_count <= 0) THEN
        RAISE EXCEPTION 'personal course inspection requires a timestamp' USING ERRCODE='23514';
    END IF;
    IF type_code = 'LATE_RETURN' THEN
        IF NEW.contract_version >= 2 AND (NEW.occurrence_kind <> 'DATE' OR NEW.occurred_at IS NOT NULL OR NEW.class_id IS NULL OR NEW.student_id IS NULL) THEN
            RAISE EXCEPTION 'late return requires a date-only event' USING ERRCODE='23514';
        END IF;
        IF NEW.violation_count <> 1 THEN
            RAISE EXCEPTION 'late return requires one event per student' USING ERRCODE='23514';
        END IF;
    END IF;
    IF type_code = 'EVENING_SELF_STUDY' AND NEW.contract_version >= 2
       AND (NEW.occurrence_kind <> 'DATE' OR NEW.occurred_at IS NOT NULL OR NEW.violation_count <> 1 OR NEW.class_id IS NULL OR NEW.student_id IS NULL) THEN
        RAISE EXCEPTION 'evening self-study requires one date-only absence event' USING ERRCODE='23514';
    END IF;
    IF type_code IN ('DORMITORY_HYGIENE','CLASSROOM_HYGIENE','PUBLIC_DORMITORY_HYGIENE')
       AND NEW.contract_version >= 2
       AND (NEW.occurrence_kind <> 'DATE' OR NEW.occurred_at IS NOT NULL OR NEW.student_id IS NOT NULL OR NEW.class_id IS NOT NULL) THEN
        RAISE EXCEPTION 'daily object inspection requires a date and separate responsibility association' USING ERRCODE='23514';
    END IF;

    IF TG_OP = 'UPDATE' THEN
        IF type_code NOT IN ('ATTENDANCE_RATE','UNATTENDED_CLASSROOM') AND EXISTS(SELECT 1 FROM attendance_details WHERE record_id=NEW.id) THEN RAISE EXCEPTION 'existing inspection detail type mismatch' USING ERRCODE='23514'; END IF;
        IF type_code <> 'MORNING_ATTENDANCE' AND EXISTS(SELECT 1 FROM morning_exercise_details WHERE record_id=NEW.id) THEN RAISE EXCEPTION 'existing inspection detail type mismatch' USING ERRCODE='23514'; END IF;
        IF type_code <> 'LATE_RETURN' AND EXISTS(SELECT 1 FROM late_return_details WHERE record_id=NEW.id) THEN RAISE EXCEPTION 'existing inspection detail type mismatch' USING ERRCODE='23514'; END IF;
        IF type_code <> 'DORMITORY_HYGIENE' AND EXISTS(SELECT 1 FROM dorm_hygiene_details WHERE record_id=NEW.id) THEN RAISE EXCEPTION 'existing inspection detail type mismatch' USING ERRCODE='23514'; END IF;
        IF type_code <> 'CLASSROOM_HYGIENE' AND EXISTS(SELECT 1 FROM classroom_hygiene_details WHERE record_id=NEW.id) THEN RAISE EXCEPTION 'existing inspection detail type mismatch' USING ERRCODE='23514'; END IF;
        IF type_code <> 'PUBLIC_DORMITORY_HYGIENE' AND EXISTS(SELECT 1 FROM public_dormitory_hygiene_details WHERE record_id=NEW.id) THEN RAISE EXCEPTION 'existing inspection detail type mismatch' USING ERRCODE='23514'; END IF;
        IF type_code NOT IN ('DORMITORY_HYGIENE','CLASSROOM_HYGIENE','PUBLIC_DORMITORY_HYGIENE') AND EXISTS(SELECT 1 FROM inspection_responsibility_classes WHERE record_id=NEW.id) THEN RAISE EXCEPTION 'existing inspection detail type mismatch' USING ERRCODE='23514'; END IF;
    END IF;
    RETURN NEW;
END;
$$;

-- 失败关闭：责任人不是恰好一名的历史宿舍/公共宿舍卫生记录会让唯一身份失去意义，
-- 必须先人工核对，不允许带病迁移。
DO $$
DECLARE student_conflicts bigint;
DECLARE dorm_conflicts bigint;
BEGIN
    SELECT count(*) INTO student_conflicts
    FROM inspection_records r
    JOIN inspection_types t ON t.id = r.inspection_type_id
    WHERE t.code IN ('DORMITORY_HYGIENE', 'PUBLIC_DORMITORY_HYGIENE')
      AND (SELECT count(*) FROM inspection_responsibility_students rs WHERE rs.record_id = r.id) <> 1;

    IF student_conflicts > 0 THEN
        RAISE EXCEPTION 'migration 094 stopped: % dormitory hygiene records do not have exactly one responsible student; resolve them in a reviewed data correction before retrying', student_conflicts;
    END IF;

    SELECT count(*) INTO dorm_conflicts
    FROM inspection_records r
    JOIN inspection_types t ON t.id = r.inspection_type_id
    WHERE t.code = 'PUBLIC_DORMITORY_HYGIENE'
      AND (SELECT count(*) FROM inspection_responsibility_dormitories rd WHERE rd.record_id = r.id) <> 1;

    IF dorm_conflicts > 0 THEN
        RAISE EXCEPTION 'migration 094 stopped: % public dormitory hygiene records do not have exactly one responsible dormitory; resolve them in a reviewed data correction before retrying', dorm_conflicts;
    END IF;
END;
$$;

DO $$
DECLARE conflicts bigint;
BEGIN
    SELECT count(*) INTO conflicts
    FROM inspection_records r
    JOIN inspection_types t ON t.id = r.inspection_type_id
    WHERE t.code = 'CLASSROOM_HYGIENE'
      AND (SELECT count(*) FROM inspection_responsibility_students rs WHERE rs.record_id = r.id) <> 1;

    IF conflicts > 0 THEN
        RAISE EXCEPTION 'migration 094 stopped: % classroom hygiene records do not have exactly one responsible student; resolve them in a reviewed data correction before retrying', conflicts;
    END IF;
END;
$$;

-- 仅在对象与责任人同时存在的前提下收窄唯一身份。
UPDATE inspection_records r
SET dedup_policy = 4,
    dedup_class_id = (SELECT rc.class_id FROM inspection_responsibility_classes rc WHERE rc.record_id = r.id LIMIT 1),
    dedup_student_id = (SELECT rs.student_id FROM inspection_responsibility_students rs WHERE rs.record_id = r.id)
FROM inspection_types t
WHERE t.id = r.inspection_type_id AND t.code = 'CLASSROOM_HYGIENE';

-- dedup_key 必须与 Go 端 detailDuplicateKey 的拼接顺序逐字节一致：
-- semesterId, weekId, inspectionTypeId, classroomId, date, responsibleStudentId，以 0x1f 分隔。
UPDATE inspection_records r
SET dedup_key = encode(sha256(convert_to(
        r.semester_id::text || chr(31) || r.week_id::text || chr(31) ||
        r.inspection_type_id::text || chr(31) || c.classroom_id::text || chr(31) ||
        to_char(r.dedup_date,'YYYY-MM-DD') || chr(31) || r.dedup_student_id::text, 'UTF8')), 'hex')
FROM classroom_hygiene_details c
WHERE c.record_id = r.id AND r.dedup_policy = 4 AND r.dedup_student_id IS NOT NULL;

-- 037 的 uq_inspection_records_daily_hygiene 只覆盖 dedup_policy = 3，
-- 教室卫生改为 4 后自动脱离该索引，宿舍类随后回填。
-- 本事务前面的 UPDATE 留下了 inspection_records 上的延迟约束事件，
-- 不先结清就无法在同一事务里建索引。
SET CONSTRAINTS ALL IMMEDIATE;
CREATE UNIQUE INDEX IF NOT EXISTS uq_inspection_records_daily_hygiene_person
    ON inspection_records(semester_id, week_id, inspection_type_id, dedup_object_id, dedup_date, dedup_student_id)
    WHERE deleted_at IS NULL AND dedup_policy = 4
      AND dedup_object_id IS NOT NULL AND dedup_date IS NOT NULL AND dedup_student_id IS NOT NULL;

DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_trigger WHERE tgname = 'inspection_responsibility_students_responsibility_guard' AND tgrelid = 'inspection_responsibility_students'::regclass AND NOT tgisinternal) THEN
        CREATE CONSTRAINT TRIGGER inspection_responsibility_students_responsibility_guard
        AFTER INSERT OR UPDATE OR DELETE ON inspection_responsibility_students
        DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_hygiene_has_responsibility();
    END IF;
END $$;
-- 回填宿舍卫生与公共宿舍卫生历史记录到 dedup_policy = 4，自动脱离 037 的 policy = 3 索引并进入
-- 上方创建或复用的 uq_inspection_records_daily_hygiene_person 唯一索引。
UPDATE inspection_records r
SET dedup_policy = 4,
    dedup_object_id = d.dormitory_id,
    dedup_class_id = (SELECT rc.class_id FROM inspection_responsibility_classes rc WHERE rc.record_id = r.id LIMIT 1),
    dedup_student_id = (SELECT rs.student_id FROM inspection_responsibility_students rs WHERE rs.record_id = r.id)
FROM dorm_hygiene_details d, inspection_types t
WHERE d.record_id = r.id AND t.id = r.inspection_type_id AND t.code = 'DORMITORY_HYGIENE';

UPDATE inspection_records r
SET dedup_policy = 4,
    dedup_object_id = (SELECT rd.dormitory_id FROM inspection_responsibility_dormitories rd WHERE rd.record_id = r.id),
    dedup_class_id = (SELECT rc.class_id FROM inspection_responsibility_classes rc WHERE rc.record_id = r.id LIMIT 1),
    dedup_student_id = (SELECT rs.student_id FROM inspection_responsibility_students rs WHERE rs.record_id = r.id)
FROM inspection_types t
WHERE t.id = r.inspection_type_id AND t.code = 'PUBLIC_DORMITORY_HYGIENE';

-- dedup_key 必须与 Go 端 detailDuplicateKey 的拼接顺序逐字节一致：
-- semesterId, weekId, inspectionTypeId, dormitoryId(或 responsibleDormitoryIds[0]), date, responsibleStudentId，以 0x1f 分隔。
UPDATE inspection_records r
SET dedup_key = encode(sha256(convert_to(
        r.semester_id::text || chr(31) || r.week_id::text || chr(31) ||
        r.inspection_type_id::text || chr(31) || r.dedup_object_id::text || chr(31) ||
        to_char(r.dedup_date,'YYYY-MM-DD') || chr(31) || r.dedup_student_id::text, 'UTF8')), 'hex')
FROM inspection_types t
WHERE t.id = r.inspection_type_id
  AND t.code IN ('DORMITORY_HYGIENE', 'PUBLIC_DORMITORY_HYGIENE')
  AND r.dedup_policy = 4
  AND r.dedup_object_id IS NOT NULL
  AND r.dedup_student_id IS NOT NULL;
