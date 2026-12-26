-- Customer self sign-up asks what Any Call's sign-up asks (26 Dec 2026): a username to sign in with,
-- and Telegram and WhatsApp to reach the customer. username is NULL until set, so many customers
-- without one never clash on the unique key.
ALTER TABLE customers ADD COLUMN IF NOT EXISTS username VARCHAR(32) NULL AFTER name;
ALTER TABLE customers ADD COLUMN IF NOT EXISTS telegram VARCHAR(64) NOT NULL DEFAULT '' AFTER telegram_chat_id;
ALTER TABLE customers ADD COLUMN IF NOT EXISTS whatsapp VARCHAR(32) NOT NULL DEFAULT '' AFTER telegram;
CREATE UNIQUE INDEX IF NOT EXISTS uq_cust_username ON customers (username);
INSERT IGNORE INTO settings (k, v) VALUES ('portal_signup_contacts', 'required');
