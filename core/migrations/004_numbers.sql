-- Any Call Switch v0.3: inbound numbers (DIDs and toll-free).

-- ---------------------------------------------------------------- call records know their direction
ALTER TABLE cdrs
  ADD COLUMN direction ENUM('out','in') NOT NULL DEFAULT 'out' AFTER uniqueid,
  ADD COLUMN did_id INT NULL AFTER direction,
  ADD KEY (did_id, started_at);
ALTER TABLE cdrs_archive
  ADD COLUMN direction ENUM('out','in') NOT NULL DEFAULT 'out' AFTER uniqueid,
  ADD COLUMN did_id INT NULL AFTER direction;

-- ---------------------------------------------------------------- numbers
CREATE TABLE dids (
  id             INT AUTO_INCREMENT PRIMARY KEY,
  number         VARCHAR(32) NOT NULL,
  country        VARCHAR(60) NOT NULL DEFAULT '',
  carrier_id     INT NULL,
  customer_id    INT NULL,
  status         ENUM('available','active','suspended') NOT NULL DEFAULT 'available',
  monthly_price  DECIMAL(16,6) NOT NULL DEFAULT 0,
  minute_price   DECIMAL(16,6) NOT NULL DEFAULT 0,
  dest_type      ENUM('none','sip','forward') NOT NULL DEFAULT 'none',
  sip_account_id INT NULL,
  forward_to     VARCHAR(32) NOT NULL DEFAULT '',
  bill_day       TINYINT NOT NULL DEFAULT 0,
  next_bill_on   DATE NULL,
  created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (number),
  KEY (status, country),
  KEY (customer_id),
  KEY (next_bill_on),
  CONSTRAINT fk_did_carrier FOREIGN KEY (carrier_id) REFERENCES carriers(id) ON DELETE SET NULL,
  CONSTRAINT fk_did_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE SET NULL,
  CONSTRAINT fk_did_sip FOREIGN KEY (sip_account_id) REFERENCES sip_accounts(id) ON DELETE SET NULL
) ENGINE=InnoDB;

-- every money or ownership event on a number; (did_id, customer_id, action, period) makes monthly
-- billing run once per month per owner. period is the billing date for renew/suspend/resume, NULL otherwise.
CREATE TABLE did_orders (
  id          BIGINT AUTO_INCREMENT PRIMARY KEY,
  did_id      INT NULL,
  number      VARCHAR(32) NOT NULL,
  customer_id INT NULL,
  action      ENUM('buy','renew','release','suspend','resume','assign') NOT NULL,
  period      VARCHAR(10) NULL,
  amount      DECIMAL(16,6) NOT NULL DEFAULT 0,
  note        VARCHAR(255) NOT NULL DEFAULT '',
  created_by  VARCHAR(64) NOT NULL DEFAULT '',
  created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY once_per_period (did_id, customer_id, action, period),
  KEY (customer_id, created_at),
  CONSTRAINT fk_dord_did FOREIGN KEY (did_id) REFERENCES dids(id) ON DELETE SET NULL,
  CONSTRAINT fk_dord_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE SET NULL
) ENGINE=InnoDB;
