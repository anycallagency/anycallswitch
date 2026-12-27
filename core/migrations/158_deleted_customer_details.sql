-- What an invoice prints stays with a deleted customer until the name is erased (27 Dec 2026). Customers who
-- were deleted before this keep only their name and company.
-- hide_sip: a portal session opened by staff whose role may not see SIP passwords.
ALTER TABLE deleted_customers
  ADD COLUMN IF NOT EXISTS email      VARCHAR(160) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS username   VARCHAR(32)  NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS address    VARCHAR(200) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS city       VARCHAR(80)  NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS country    VARCHAR(80)  NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS vat_number VARCHAR(40)  NOT NULL DEFAULT '';
ALTER TABLE portal_sessions ADD COLUMN IF NOT EXISTS hide_sip TINYINT(1) NOT NULL DEFAULT 0;
