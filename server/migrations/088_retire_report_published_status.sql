-- 周报只有 finalize 一个流转入口，PUBLISHED / ARCHIVED 从未有对应路由或按钮，
-- 也不可能被写入。这里把状态枚举收敛到实际可达的 5 个值，并移除仅服务于
-- 「发布」的两个字段，避免状态机承诺一条不存在的流程。

DO $$
DECLARE
    stray_reports bigint;
BEGIN
    SELECT count(*) INTO stray_reports
    FROM weekly_reports
    WHERE status IN ('PUBLISHED', 'ARCHIVED');
    IF stray_reports > 0 THEN
        RAISE EXCEPTION 'weekly_reports still has % row(s) in PUBLISHED/ARCHIVED; review them before applying 088', stray_reports;
    END IF;
END;
$$;

ALTER TABLE weekly_reports DROP CONSTRAINT IF EXISTS weekly_reports_publish_fields_check;
ALTER TABLE weekly_reports DROP CONSTRAINT IF EXISTS weekly_reports_finalization_fields_check;
ALTER TABLE weekly_reports DROP CONSTRAINT IF EXISTS weekly_reports_status_check;

ALTER TABLE weekly_reports
    ADD CONSTRAINT weekly_reports_status_check
        CHECK (status IN ('DRAFT', 'PENDING_REVIEW', 'RETURNED', 'FINALIZING', 'FINALIZED')),
    ADD CONSTRAINT weekly_reports_finalization_fields_check
        CHECK (status <> 'FINALIZED' OR (finalized_by IS NOT NULL AND finalized_at IS NOT NULL));

ALTER TABLE weekly_reports DROP COLUMN IF EXISTS published_by;
ALTER TABLE weekly_reports DROP COLUMN IF EXISTS published_at;
