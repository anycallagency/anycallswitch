-- News from Any Call, shown to the admins of this switch in a floating window. Any Call sends the live
-- items in every 5-minute licence check-in reply. This table keeps them and who has read them here.
CREATE TABLE IF NOT EXISTS anycall_news (
  id            INT NOT NULL PRIMARY KEY,           -- Any Call's own id
  title         VARCHAR(120) NOT NULL,
  body          TEXT NOT NULL,
  level         ENUM('info','update','warning','critical') NOT NULL DEFAULT 'info',
  link_url      VARCHAR(255) NOT NULL DEFAULT '',
  link_label    VARCHAR(60)  NOT NULL DEFAULT '',
  published_at  DATETIME NOT NULL,
  received_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  read_at       DATETIME NULL,                      -- first time any admin opened it
  read_by       VARCHAR(80) NOT NULL DEFAULT '',
  reported      TINYINT(1) NOT NULL DEFAULT 0       -- the read was told to Any Call
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Crypto as a manual top-up method: the customer sends coins to the admin's wallet address and records
-- the transaction id, and the admin confirms it under Payments, as with a bank transfer.
ALTER TABLE payment_methods
  ADD COLUMN IF NOT EXISTS manual_kind ENUM('bank','crypto') NOT NULL DEFAULT 'bank',
  ADD COLUMN IF NOT EXISTS coin VARCHAR(16) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS network VARCHAR(40) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS address VARCHAR(160) NOT NULL DEFAULT '';
