-- Rename the ATTENDANCE_RATE inspection type display name from 到课率 to 旷课.
-- Percentage metrics in weekly reports and Word tables continue to display 到课率.
-- User-editable report_output_settings cover text is intentionally left untouched
-- here so changes go through the versioned settings UI with full audit logging.
UPDATE inspection_types
SET name = '旷课'
WHERE code = 'ATTENDANCE_RATE' AND name = '到课率';

-- Rename discipline rule groups that were named after the old inspection type
-- (skipping any rule version that already has a group named 旷课).
UPDATE discipline_rule_groups g
SET name = '旷课'
WHERE g.name = '到课率'
  AND EXISTS (
      SELECT 1
      FROM discipline_rule_group_terms t
      JOIN inspection_types it ON it.id = t.inspection_type_id
      WHERE t.group_id = g.id AND it.code = 'ATTENDANCE_RATE'
  )
  AND NOT EXISTS (
      SELECT 1
      FROM discipline_rule_groups conflict
      WHERE conflict.version_id = g.version_id AND conflict.name = '旷课'
  );

UPDATE discipline_rule_group_terms t
SET inspection_type_name = '旷课'
FROM inspection_types it
WHERE t.inspection_type_id = it.id
  AND it.code = 'ATTENDANCE_RATE'
  AND t.inspection_type_name = '到课率';
