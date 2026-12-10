-- Rename the ATTENDANCE_RATE inspection type display name from 到课率 to 旷课.
-- Percentage metrics in weekly reports and Word tables continue to display 到课率.
UPDATE inspection_types
SET name = '旷课'
WHERE code = 'ATTENDANCE_RATE' AND name = '到课率';

UPDATE report_output_settings
SET
    introduction = replace(replace(introduction, '到课率检查情况', '旷课检查情况'), '到课率检查通报', '旷课检查通报'),
    introduction_document_json = CASE
        WHEN introduction_document_json IS NULL THEN NULL
        ELSE replace(replace(introduction_document_json::text, '到课率检查情况', '旷课检查情况'), '到课率检查通报', '旷课检查通报')::jsonb
    END
WHERE introduction LIKE '%到课率检查%'
   OR introduction_document_json::text LIKE '%到课率检查%';
