UPDATE settings
SET value = '小明 API', updated_at = NOW()
WHERE key IN ('site_name', 'smtp_from_name', 'PRODUCT_NAME_PREFIX')
  AND value = 'Sub2API';

UPDATE settings
SET value = '统一模型接入与用量工作台', updated_at = NOW()
WHERE key = 'site_subtitle'
  AND value = 'Subscription to API Conversion Platform';
