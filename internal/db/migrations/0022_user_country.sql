ALTER TABLE users ADD COLUMN IF NOT EXISTS country_code TEXT NOT NULL DEFAULT '';

UPDATE users
SET country_code = CASE
    WHEN is_admin OR phone IS NULL OR phone = '' THEN ''
    WHEN phone LIKE '52%' AND length(phone) = 12 THEN 'mx'
    WHEN phone LIKE '57%' AND length(phone) = 12 THEN 'co'
    ELSE 'br'
END
WHERE country_code = '';
