ALTER TABLE users DROP CONSTRAINT IF EXISTS users_phone_key;

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_country_phone
    ON users (country_code, phone)
    WHERE phone IS NOT NULL AND phone <> '';
