-- Any Call Switch v0.4: resellers (own wallet, buy-rate plan, own customers and portal) and app users.

-- ---------------------------------------------------------------- resellers
-- A reseller is a business that sells calls under its own brand. Its wallet is a
-- prepaid float: every call by one of its customers charges the customer at the
-- reseller's sell price and the wallet at the reseller's buy price.
CREATE TABLE resellers (
  id                INT AUTO_INCREMENT PRIMARY KEY,
  name              VARCHAR(120) NOT NULL,
  slug              VARCHAR(60) NOT NULL UNIQUE,
  username          VARCHAR(100) NOT NULL UNIQUE,
  email             VARCHAR(160) NOT NULL UNIQUE,
  password_hash     VARCHAR(100) NOT NULL DEFAULT '',
  must_change       TINYINT(1) NOT NULL DEFAULT 0,
  status            ENUM('active','suspended','closed') NOT NULL DEFAULT 'active',
  balance           DECIMAL(16,6) NOT NULL DEFAULT 0,
  credit_limit      DECIMAL(16,6) NOT NULL DEFAULT 0,
  currency          CHAR(3) NOT NULL DEFAULT 'USD',
  buy_plan_id       INT NULL,
  total_funded      DECIMAL(16,6) NOT NULL DEFAULT 0,
  refill_factor     DECIMAL(10,2) NULL,              -- NULL = the default, -1 = no cap
  refilled_total    DECIMAL(16,6) NOT NULL DEFAULT 0, -- credit given to customers minus credit taken back
  max_customers     INT NOT NULL DEFAULT 0,
  numbers_enabled   TINYINT(1) NOT NULL DEFAULT 0,
  phone             VARCHAR(40) NOT NULL DEFAULT '',
  country           VARCHAR(80) NOT NULL DEFAULT '',
  notes             TEXT NULL,
  brand_name        VARCHAR(120) NOT NULL DEFAULT '',
  page_title        VARCHAR(120) NOT NULL DEFAULT '',
  primary_color     VARCHAR(7) NOT NULL DEFAULT '',
  accent_color      VARCHAR(7) NOT NULL DEFAULT '',
  logo              MEDIUMTEXT NULL,                  -- a data: URL, at most 1 MB
  support_email     VARCHAR(160) NOT NULL DEFAULT '',
  support_phone     VARCHAR(40) NOT NULL DEFAULT '',
  custom_domain     VARCHAR(190) NULL UNIQUE,
  domain_status     ENUM('none','pending','active','failed') NOT NULL DEFAULT 'none',
  domain_note       VARCHAR(255) NOT NULL DEFAULT '',
  domain_checked_at DATETIME NULL,
  last_login_at     DATETIME NULL,
  created_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (status),
  CONSTRAINT fk_res_plan FOREIGN KEY (buy_plan_id) REFERENCES rate_plans(id) ON DELETE SET NULL
) ENGINE=InnoDB;

ALTER TABLE customers
  ADD COLUMN reseller_id INT NULL AFTER account_manager_id,
  ADD KEY (reseller_id),
  ADD CONSTRAINT fk_cust_reseller FOREIGN KEY (reseller_id) REFERENCES resellers(id) ON DELETE SET NULL;

CREATE TABLE reseller_sessions (
  token_hash   CHAR(64) PRIMARY KEY,
  reseller_id  INT NOT NULL,
  ip           VARCHAR(45) NOT NULL DEFAULT '',
  user_agent   VARCHAR(200) NOT NULL DEFAULT '',
  created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  last_seen_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  expires_at   DATETIME NOT NULL,
  KEY (reseller_id),
  CONSTRAINT fk_rsess_res FOREIGN KEY (reseller_id) REFERENCES resellers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- Wallet money (topup, adjust, refund) changes the balance. Refill and takeback
-- move credit to or from one of the reseller's customers and leave the wallet as it is.
CREATE TABLE reseller_ledger (
  id                     BIGINT AUTO_INCREMENT PRIMARY KEY,
  reseller_id            INT NOT NULL,
  kind                   ENUM('topup','adjust','refund','refill','takeback') NOT NULL,
  amount                 DECIMAL(16,6) NOT NULL,
  balance_before         DECIMAL(16,6) NOT NULL,
  balance_after          DECIMAL(16,6) NOT NULL,
  customer_id            INT NULL,
  customer_balance_after DECIMAL(16,6) NULL,
  note                   VARCHAR(255) NOT NULL DEFAULT '',
  created_by             VARCHAR(64) NOT NULL DEFAULT '',
  created_at             DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (reseller_id, created_at),
  CONSTRAINT fk_rled_res FOREIGN KEY (reseller_id) REFERENCES resellers(id) ON DELETE CASCADE,
  CONSTRAINT fk_rled_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE SET NULL
) ENGINE=InnoDB;

-- Recharge requests a reseller sends from the portal; staff approve them.
CREATE TABLE reseller_topups (
  id                 BIGINT AUTO_INCREMENT PRIMARY KEY,
  reseller_id        INT NOT NULL,
  payment_method_id  INT NULL,
  amount             DECIMAL(16,6) NOT NULL,
  reference          VARCHAR(120) NOT NULL DEFAULT '',
  note               VARCHAR(255) NOT NULL DEFAULT '',
  status             ENUM('pending','approved','rejected') NOT NULL DEFAULT 'pending',
  ledger_id          BIGINT NULL,
  decided_by         VARCHAR(64) NOT NULL DEFAULT '',
  decided_at         DATETIME NULL,
  created_at         DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (reseller_id, created_at),
  KEY (status),
  CONSTRAINT fk_rtop_res FOREIGN KEY (reseller_id) REFERENCES resellers(id) ON DELETE CASCADE,
  CONSTRAINT fk_rtop_pm FOREIGN KEY (payment_method_id) REFERENCES payment_methods(id) ON DELETE SET NULL
) ENGINE=InnoDB;

-- The reseller side of each call: what the wallet paid (buy) next to what the
-- customer paid (sell). One row per call record, written in the same transaction.
CREATE TABLE reseller_charges (
  cdr_id       BIGINT PRIMARY KEY,
  reseller_id  INT NOT NULL,
  customer_id  INT NOT NULL,
  started_at   DATETIME NOT NULL,
  billsec      INT NOT NULL DEFAULT 0,
  prefix       VARCHAR(20) NOT NULL DEFAULT '',
  buy_rate     DECIMAL(16,6) NOT NULL DEFAULT 0,
  cost         DECIMAL(16,6) NOT NULL DEFAULT 0,
  charge       DECIMAL(16,6) NOT NULL DEFAULT 0,
  priced_by    ENUM('buy_plan','sell_price') NOT NULL DEFAULT 'buy_plan',
  KEY (reseller_id, started_at),
  KEY (customer_id, started_at),
  CONSTRAINT fk_rchg_res FOREIGN KEY (reseller_id) REFERENCES resellers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- A reseller's own plan: a rate plan priced as a markup over its buy-rate plan.
CREATE TABLE reseller_plans (
  id              INT AUTO_INCREMENT PRIMARY KEY,
  reseller_id     INT NOT NULL,
  rate_plan_id    INT NOT NULL UNIQUE,
  name            VARCHAR(80) NOT NULL,
  markup_percent  DECIMAL(8,3) NOT NULL DEFAULT 0,
  description     VARCHAR(255) NOT NULL DEFAULT '',
  status          ENUM('active','disabled') NOT NULL DEFAULT 'active',
  synced_at       DATETIME NULL,
  created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (reseller_id, name),
  CONSTRAINT fk_rplan_res FOREIGN KEY (reseller_id) REFERENCES resellers(id) ON DELETE CASCADE,
  CONSTRAINT fk_rplan_plan FOREIGN KEY (rate_plan_id) REFERENCES rate_plans(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- app users
-- One row per sign-in from the desktop or mobile app. The platform is read from
-- the free-text device name the app sends at sign-in.
CREATE TABLE app_sessions (
  id            BIGINT AUTO_INCREMENT PRIMARY KEY,
  customer_id   INT NOT NULL,
  token_hash    CHAR(64) NOT NULL UNIQUE,
  device        VARCHAR(80) NOT NULL DEFAULT '',
  platform      ENUM('windows','ios','android','unknown') NOT NULL DEFAULT 'unknown',
  app_version   VARCHAR(40) NOT NULL DEFAULT '',
  ip            VARCHAR(45) NOT NULL DEFAULT '',
  created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  last_seen_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  expires_at    DATETIME NOT NULL,
  revoked_at    DATETIME NULL,
  KEY (customer_id),
  KEY (platform),
  CONSTRAINT fk_app_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

INSERT IGNORE INTO settings (k, v) VALUES
  ('reseller_refill_factor', '5'),
  ('reseller_domain_target', ''),
  ('app_session_days', '90');
