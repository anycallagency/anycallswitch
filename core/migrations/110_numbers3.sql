-- Any Call Switch v0.4 round 2 (numbers builder): number security and texting, IP forwarding with failover,
-- connection fee on custom prices, per-type provider rates, SMS sender names, sender rules by country,
-- bulk SMS jobs and refund reasons. Version 110 sits apart from the 0xx files so it cannot collide.

ALTER TABLE dids
  MODIFY dest_type ENUM('none','sip','forward','ip') NOT NULL DEFAULT 'none',
  ADD COLUMN forward_ip       VARCHAR(80) NOT NULL DEFAULT '' AFTER forward_to,
  ADD COLUMN failover_to      VARCHAR(32) NOT NULL DEFAULT '' AFTER forward_ip,
  ADD COLUMN sms_enabled      TINYINT(1) NOT NULL DEFAULT 0,
  ADD COLUMN sip_allowed      TINYINT(1) NOT NULL DEFAULT 1,
  ADD COLUMN outbound_allowed TINYINT(1) NOT NULL DEFAULT 1,
  ADD COLUMN callerid_allowed TINYINT(1) NOT NULL DEFAULT 1,
  ADD COLUMN outbound_blocked TINYINT(1) NOT NULL DEFAULT 0,
  ADD COLUMN dedicated_ip     VARCHAR(64) NOT NULL DEFAULT '',
  ADD COLUMN dedicated_port   INT NULL;

-- a fee per answered inbound call, on top of the per-minute price (NULL = none / inherit)
ALTER TABLE number_prices
  ADD COLUMN connect_price DECIMAL(16,6) NULL AFTER minute_price;
ALTER TABLE dids
  ADD COLUMN connect_price DECIMAL(16,6) NOT NULL DEFAULT 0 AFTER minute_price;

-- the provider's default prices for one number type; stocking a number of that type starts from these
CREATE TABLE number_provider_rates (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  provider_id   INT NOT NULL,
  number_type   ENUM('local','tollfree','mobile','national','other') NOT NULL,
  setup_price   DECIMAL(16,6) NULL,
  monthly_price DECIMAL(16,6) NULL,
  minute_price  DECIMAL(16,6) NULL,
  setup_cost    DECIMAL(16,6) NULL,
  monthly_cost  DECIMAL(16,6) NULL,
  minute_cost   DECIMAL(16,6) NULL,
  UNIQUE KEY (provider_id, number_type),
  CONSTRAINT fk_nprate_prov FOREIGN KEY (provider_id) REFERENCES number_providers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

ALTER TABLE number_providers
  ADD COLUMN sms_only TINYINT(1) NOT NULL DEFAULT 0;

-- ---------------------------------------------------------------- SMS
-- a name a customer wants to send from (letters instead of a number); staff approve each one
CREATE TABLE sms_senders (
  id          INT AUTO_INCREMENT PRIMARY KEY,
  customer_id INT NOT NULL,
  sender      VARCHAR(11) NOT NULL,
  use_case    VARCHAR(300) NOT NULL DEFAULT '',
  status      ENUM('pending','approved','rejected') NOT NULL DEFAULT 'pending',
  note        VARCHAR(300) NOT NULL DEFAULT '',
  reviewed_by VARCHAR(64) NOT NULL DEFAULT '',
  reviewed_at DATETIME NULL,
  created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (customer_id, sender),
  KEY (status),
  CONSTRAINT fk_smss_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- what sender a country accepts: any, a number only, or always one fixed sender
CREATE TABLE sms_sender_rules (
  id         INT AUTO_INCREMENT PRIMARY KEY,
  prefix     VARCHAR(16) NOT NULL UNIQUE,
  country    VARCHAR(80) NOT NULL DEFAULT '',
  rule       ENUM('any','number','fixed') NOT NULL DEFAULT 'any',
  sender     VARCHAR(20) NOT NULL DEFAULT '',
  note       VARCHAR(200) NOT NULL DEFAULT ''
) ENGINE=InnoDB;

-- one bulk send: many recipients, one text
CREATE TABLE sms_jobs (
  id          INT AUTO_INCREMENT PRIMARY KEY,
  customer_id INT NOT NULL,
  name        VARCHAR(120) NOT NULL DEFAULT '',
  sender      VARCHAR(20) NOT NULL DEFAULT '',
  body        TEXT NOT NULL,
  total       INT NOT NULL DEFAULT 0,
  refused     INT NOT NULL DEFAULT 0,
  status      ENUM('running','done','cancelled') NOT NULL DEFAULT 'running',
  created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (customer_id, id),
  CONSTRAINT fk_smsj_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

ALTER TABLE sms_messages
  ADD COLUMN job_id        INT NULL AFTER customer_id,
  ADD COLUMN refund_reason VARCHAR(200) NOT NULL DEFAULT '' AFTER refunded,
  ADD COLUMN read_at       DATETIME NULL,
  ADD KEY (job_id);

ALTER TABLE esim_orders
  ADD COLUMN refund_reason VARCHAR(200) NOT NULL DEFAULT '' AFTER error;
