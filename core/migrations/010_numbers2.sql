-- Any Call Switch v0.4: number providers, our cost, per-customer number prices and KYC review.

-- ---------------------------------------------------------------- the companies numbers are bought from
CREATE TABLE number_providers (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  name          VARCHAR(80) NOT NULL,
  ips           VARCHAR(255) NOT NULL DEFAULT '',
  note          VARCHAR(255) NOT NULL DEFAULT '',
  enabled       TINYINT(1) NOT NULL DEFAULT 1,
  setup_cost    DECIMAL(16,6) NOT NULL DEFAULT 0,
  monthly_cost  DECIMAL(16,6) NOT NULL DEFAULT 0,
  minute_cost   DECIMAL(16,6) NOT NULL DEFAULT 0,
  setup_price   DECIMAL(16,6) NOT NULL DEFAULT 0,
  monthly_price DECIMAL(16,6) NOT NULL DEFAULT 0,
  minute_price  DECIMAL(16,6) NOT NULL DEFAULT 0,
  created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (name)
) ENGINE=InnoDB;

-- money we paid a provider (or corrections); what we owe comes from number orders and incoming minutes
CREATE TABLE number_provider_payments (
  id          INT AUTO_INCREMENT PRIMARY KEY,
  provider_id INT NOT NULL,
  amount      DECIMAL(16,6) NOT NULL,
  kind        ENUM('payment','adjust') NOT NULL DEFAULT 'payment',
  reference   VARCHAR(80) NOT NULL DEFAULT '',
  note        VARCHAR(255) NOT NULL DEFAULT '',
  created_by  VARCHAR(64) NOT NULL DEFAULT '',
  created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (provider_id, created_at),
  CONSTRAINT fk_npay_prov FOREIGN KEY (provider_id) REFERENCES number_providers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- numbers: provider, type, KYC, our cost
ALTER TABLE dids
  MODIFY status ENUM('available','reserved','active','suspended','blocked') NOT NULL DEFAULT 'available',
  ADD COLUMN provider_id  INT NULL AFTER carrier_id,
  ADD COLUMN number_type  ENUM('local','tollfree','mobile','national','other') NOT NULL DEFAULT 'local' AFTER country,
  ADD COLUMN area_code    VARCHAR(10) NOT NULL DEFAULT '' AFTER number_type,
  ADD COLUMN kyc_required TINYINT(1) NOT NULL DEFAULT 0 AFTER area_code,
  ADD COLUMN listed       TINYINT(1) NOT NULL DEFAULT 1 AFTER kyc_required,
  ADD COLUMN setup_price  DECIMAL(16,6) NOT NULL DEFAULT 0 AFTER status,
  ADD COLUMN setup_cost   DECIMAL(16,6) NOT NULL DEFAULT 0 AFTER minute_price,
  ADD COLUMN monthly_cost DECIMAL(16,6) NOT NULL DEFAULT 0 AFTER setup_cost,
  ADD COLUMN minute_cost  DECIMAL(16,6) NOT NULL DEFAULT 0 AFTER monthly_cost,
  ADD COLUMN reserved_at  DATETIME NULL AFTER next_bill_on,
  ADD KEY (provider_id),
  ADD CONSTRAINT fk_did_prov FOREIGN KEY (provider_id) REFERENCES number_providers(id) ON DELETE SET NULL;

ALTER TABLE did_orders
  MODIFY action ENUM('buy','renew','release','suspend','resume','assign','reserve','activate','block','unblock','refund') NOT NULL,
  ADD COLUMN cost        DECIMAL(16,6) NOT NULL DEFAULT 0 AFTER amount,
  ADD COLUMN provider_id INT NULL AFTER cost,
  ADD KEY (provider_id, created_at),
  ADD KEY (created_at);

-- ---------------------------------------------------------------- per-customer number prices
-- The most specific row wins: one number, then a number type (of a provider), then a provider, then all.
-- A NULL price leaves that part at the list price.
CREATE TABLE number_prices (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  customer_id   INT NOT NULL,
  scope         ENUM('all','provider','type','number') NOT NULL DEFAULT 'all',
  provider_id   INT NULL,
  number_type   VARCHAR(10) NOT NULL DEFAULT '',
  did_id        INT NULL,
  setup_price   DECIMAL(16,6) NULL,
  monthly_price DECIMAL(16,6) NULL,
  minute_price  DECIMAL(16,6) NULL,
  note          VARCHAR(160) NOT NULL DEFAULT '',
  created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (customer_id),
  CONSTRAINT fk_nprice_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE,
  CONSTRAINT fk_nprice_prov FOREIGN KEY (provider_id) REFERENCES number_providers(id) ON DELETE CASCADE,
  CONSTRAINT fk_nprice_did FOREIGN KEY (did_id) REFERENCES dids(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- identity checks for KYC numbers
-- One row per customer: the latest submission. Documents live under the data directory, never the web root.
CREATE TABLE kyc_submissions (
  id               INT AUTO_INCREMENT PRIMARY KEY,
  customer_id      INT NOT NULL,
  status           ENUM('submitted','approved','rejected') NOT NULL DEFAULT 'submitted',
  use_case         TEXT NOT NULL,
  business_name    VARCHAR(160) NOT NULL DEFAULT '',
  business_details TEXT NOT NULL,
  contact          VARCHAR(160) NOT NULL DEFAULT '',
  decision_note    VARCHAR(500) NOT NULL DEFAULT '',
  reviewed_by      VARCHAR(64) NOT NULL DEFAULT '',
  reviewed_at      DATETIME NULL,
  submitted_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (customer_id),
  KEY (status),
  CONSTRAINT fk_kyc_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE kyc_documents (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  customer_id   INT NOT NULL,
  original_name VARCHAR(160) NOT NULL,
  stored_name   VARCHAR(80) NOT NULL,
  mime          VARCHAR(80) NOT NULL,
  size_bytes    INT NOT NULL,
  created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (customer_id),
  CONSTRAINT fk_kycdoc_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;
