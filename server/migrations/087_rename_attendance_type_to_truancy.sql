-- Rename the ATTENDANCE_RATE inspection type display name from 到课率 to 旷课.
-- Percentage metrics in weekly reports and Word tables continue to display 到课率.
-- User-editable report_output_settings cover text is intentionally left untouched
-- here so changes go through the versioned settings UI with full audit logging.
UPDATE inspection_types
SET name = '旷课'
WHERE code = 'ATTENDANCE_RATE' AND name = '到课率';
