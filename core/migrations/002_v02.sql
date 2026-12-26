-- Any Call Switch v0.2: the MagnusBilling 8 screens planned for v0.2.

-- ---------------------------------------------------------------- staff roles and scope
CREATE TABLE staff_roles (
  id           INT AUTO_INCREMENT PRIMARY KEY,
  name         VARCHAR(64) NOT NULL UNIQUE,
  permissions  TEXT NOT NULL,
  hide_prices  TINYINT(1) NOT NULL DEFAULT 0,
  created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB;

ALTER TABLE admin_users
  MODIFY role VARCHAR(16) NOT NULL DEFAULT 'admin',
  ADD COLUMN role_id INT NULL AFTER role,
  ADD COLUMN own_customers_only TINYINT(1) NOT NULL DEFAULT 0 AFTER role_id,
  ADD COLUMN email VARCHAR(160) NOT NULL DEFAULT '' AFTER username,
  ADD CONSTRAINT fk_admin_role FOREIGN KEY (role_id) REFERENCES staff_roles(id) ON DELETE SET NULL;

CREATE TABLE api_keys (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  name          VARCHAR(80) NOT NULL,
  key_id        CHAR(20) NOT NULL UNIQUE,
  secret_hash   CHAR(64) NOT NULL,
  access        ENUM('read','write') NOT NULL DEFAULT 'read',
  allowed_ips   VARCHAR(255) NOT NULL DEFAULT '',
  status        ENUM('active','disabled') NOT NULL DEFAULT 'active',
  created_by    VARCHAR(64) NOT NULL DEFAULT '',
  last_used_at  DATETIME NULL,
  created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- customers
ALTER TABLE customers
  ADD COLUMN phone VARCHAR(40) NOT NULL DEFAULT '' AFTER company,
  ADD COLUMN address VARCHAR(200) NOT NULL DEFAULT '' AFTER phone,
  ADD COLUMN city VARCHAR(80) NOT NULL DEFAULT '' AFTER address,
  ADD COLUMN country VARCHAR(80) NOT NULL DEFAULT '' AFTER city,
  ADD COLUMN vat_number VARCHAR(40) NOT NULL DEFAULT '' AFTER country,
  ADD COLUMN telegram_chat_id VARCHAR(32) NOT NULL DEFAULT '' AFTER vat_number,
  ADD COLUMN cps_limit INT NOT NULL DEFAULT 0 AFTER max_channels,
  ADD COLUMN max_sip_accounts INT NOT NULL DEFAULT 0 AFTER cps_limit,
  ADD COLUMN expires_on DATE NULL AFTER max_sip_accounts,
  ADD COLUMN low_balance_alert DECIMAL(16,6) NOT NULL DEFAULT 0 AFTER expires_on,
  ADD COLUMN low_balance_sent_at DATETIME NULL AFTER low_balance_alert,
  ADD COLUMN restriction ENUM('off','block_listed','only_listed') NOT NULL DEFAULT 'off' AFTER low_balance_sent_at,
  ADD COLUMN account_manager_id INT NULL AFTER restriction,
  ADD COLUMN portal_enabled TINYINT(1) NOT NULL DEFAULT 0 AFTER account_manager_id,
  ADD COLUMN portal_password_hash VARCHAR(100) NOT NULL DEFAULT '' AFTER portal_enabled,
  ADD KEY (account_manager_id),
  ADD KEY (email),
  ADD CONSTRAINT fk_cust_manager FOREIGN KEY (account_manager_id) REFERENCES admin_users(id) ON DELETE SET NULL;

CREATE TABLE portal_sessions (
  token_hash   CHAR(64) PRIMARY KEY,
  customer_id  INT NOT NULL,
  ip           VARCHAR(64) NOT NULL DEFAULT '',
  created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  expires_at   DATETIME NOT NULL,
  KEY (customer_id),
  CONSTRAINT fk_psess_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE customer_notes (
  id           BIGINT AUTO_INCREMENT PRIMARY KEY,
  customer_id  INT NOT NULL,
  note         TEXT NOT NULL,
  created_by   VARCHAR(64) NOT NULL DEFAULT '',
  created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (customer_id, created_at),
  CONSTRAINT fk_note_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE caller_ids (
  id           INT AUTO_INCREMENT PRIMARY KEY,
  customer_id  INT NOT NULL,
  number       VARCHAR(40) NOT NULL,
  name         VARCHAR(80) NOT NULL DEFAULT '',
  description  VARCHAR(160) NOT NULL DEFAULT '',
  status       ENUM('active','disabled') NOT NULL DEFAULT 'active',
  created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (customer_id, number),
  CONSTRAINT fk_cid_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE number_rules (
  id           INT AUTO_INCREMENT PRIMARY KEY,
  customer_id  INT NOT NULL,
  prefix       VARCHAR(40) NOT NULL,
  description  VARCHAR(160) NOT NULL DEFAULT '',
  created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (customer_id, prefix),
  CONSTRAINT fk_nrule_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE customer_rates (
  id           BIGINT AUTO_INCREMENT PRIMARY KEY,
  customer_id  INT NOT NULL,
  prefix       VARCHAR(20) NOT NULL,
  description  VARCHAR(80) NOT NULL DEFAULT '',
  rate         DECIMAL(16,6) NOT NULL,
  connect_fee  DECIMAL(16,6) NOT NULL DEFAULT 0,
  increment    INT NOT NULL DEFAULT 60,
  min_seconds  INT NOT NULL DEFAULT 0,
  UNIQUE KEY (customer_id, prefix),
  CONSTRAINT fk_crates_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- SIP accounts
ALTER TABLE sip_accounts
  ADD COLUMN alias VARCHAR(20) NOT NULL DEFAULT '' AFTER username,
  ADD COLUMN tech_prefix VARCHAR(20) NOT NULL DEFAULT '' AFTER callerid,
  ADD COLUMN nat ENUM('yes','no') NOT NULL DEFAULT 'yes' AFTER codecs,
  ADD COLUMN dtmf_mode ENUM('rfc4733','inband','info','auto') NOT NULL DEFAULT 'rfc4733' AFTER nat,
  ADD COLUMN qualify_seconds INT NOT NULL DEFAULT 0 AFTER dtmf_mode,
  ADD COLUMN max_contacts INT NOT NULL DEFAULT 3 AFTER qualify_seconds,
  ADD COLUMN deny VARCHAR(255) NOT NULL DEFAULT '' AFTER max_contacts,
  ADD COLUMN permit VARCHAR(255) NOT NULL DEFAULT '' AFTER deny,
  ADD COLUMN description VARCHAR(160) NOT NULL DEFAULT '' AFTER permit;

ALTER TABLE ps_endpoints
  ADD COLUMN dtmf_mode VARCHAR(20) NULL,
  ADD COLUMN deny VARCHAR(255) NULL,
  ADD COLUMN permit VARCHAR(255) NULL;

-- ---------------------------------------------------------------- carriers
ALTER TABLE carriers
  ADD COLUMN company VARCHAR(120) NOT NULL DEFAULT '' AFTER name,
  ADD COLUMN from_user VARCHAR(80) NOT NULL DEFAULT '' AFTER secret,
  ADD COLUMN from_domain VARCHAR(255) NOT NULL DEFAULT '' AFTER from_user,
  ADD COLUMN register TINYINT(1) NOT NULL DEFAULT 0 AFTER from_domain,
  ADD COLUMN cli_prefix VARCHAR(20) NOT NULL DEFAULT '' AFTER strip_digits,
  ADD COLUMN cli_strip INT NOT NULL DEFAULT 0 AFTER cli_prefix,
  ADD COLUMN dtmf_mode ENUM('rfc4733','inband','info','auto') NOT NULL DEFAULT 'rfc4733' AFTER codecs,
  ADD COLUMN qualify_seconds INT NOT NULL DEFAULT 0 AFTER dtmf_mode,
  ADD COLUMN balance DECIMAL(16,6) NOT NULL DEFAULT 0 AFTER qualify_seconds,
  ADD COLUMN stop_at_zero TINYINT(1) NOT NULL DEFAULT 0 AFTER balance;

CREATE TABLE carrier_ledger (
  id             BIGINT AUTO_INCREMENT PRIMARY KEY,
  carrier_id     INT NOT NULL,
  amount         DECIMAL(16,6) NOT NULL,
  balance_after  DECIMAL(16,6) NOT NULL,
  note           VARCHAR(255) NOT NULL DEFAULT '',
  created_by     VARCHAR(64) NOT NULL DEFAULT '',
  created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (carrier_id, created_at),
  CONSTRAINT fk_cled_carrier FOREIGN KEY (carrier_id) REFERENCES carriers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE ps_registrations (
  id                        VARCHAR(40) PRIMARY KEY,
  auth_rejection_permanent  ENUM('yes','no') NULL,
  client_uri                VARCHAR(255) NULL,
  contact_user              VARCHAR(80) NULL,
  expiration                INT NULL,
  max_retries               INT NULL,
  outbound_auth             VARCHAR(40) NULL,
  retry_interval            INT NULL,
  forbidden_retry_interval  INT NULL,
  server_uri                VARCHAR(255) NULL,
  transport                 VARCHAR(40) NULL,
  line                      ENUM('yes','no') NULL,
  endpoint                  VARCHAR(40) NULL
) ENGINE=InnoDB;

ALTER TABLE route_groups MODIFY mode ENUM('priority','lcr','weighted') NOT NULL DEFAULT 'priority';
ALTER TABLE route_group_carriers ADD COLUMN weight INT NOT NULL DEFAULT 1;

-- ---------------------------------------------------------------- rates
ALTER TABLE rate_plans
  ADD COLUMN tech_prefix VARCHAR(20) NOT NULL DEFAULT '' AFTER route_group_id,
  ADD COLUMN starting_credit DECIMAL(16,6) NOT NULL DEFAULT 0 AFTER tech_prefix;

ALTER TABLE rates
  ADD COLUMN free_seconds INT NOT NULL DEFAULT 0 AFTER min_seconds,
  ADD COLUMN route_group_id INT NULL AFTER free_seconds,
  ADD COLUMN status ENUM('active','disabled') NOT NULL DEFAULT 'active' AFTER route_group_id,
  ADD CONSTRAINT fk_rate_rg FOREIGN KEY (route_group_id) REFERENCES route_groups(id) ON DELETE SET NULL;

CREATE TABLE destinations (
  id      INT AUTO_INCREMENT PRIMARY KEY,
  prefix  VARCHAR(20) NOT NULL UNIQUE,
  name    VARCHAR(80) NOT NULL
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- money in
ALTER TABLE ledger
  MODIFY kind ENUM('topup','adjust','refund','charge','voucher','payment','starting') NOT NULL,
  ADD COLUMN paid TINYINT(1) NOT NULL DEFAULT 1 AFTER note,
  ADD COLUMN invoice_no VARCHAR(40) NOT NULL DEFAULT '' AFTER paid,
  ADD COLUMN receipt VARCHAR(80) NOT NULL DEFAULT '' AFTER invoice_no,
  ADD KEY (created_at);

CREATE TABLE payment_methods (
  id           INT AUTO_INCREMENT PRIMARY KEY,
  provider     ENUM('stripe','paypal','manual') NOT NULL,
  name         VARCHAR(80) NOT NULL,
  min_amount   DECIMAL(16,6) NOT NULL DEFAULT 5,
  max_amount   DECIMAL(16,6) NOT NULL DEFAULT 1000,
  fee_percent  DECIMAL(6,3) NOT NULL DEFAULT 0,
  public_key   VARCHAR(255) NOT NULL DEFAULT '',
  secret_key   VARCHAR(255) NOT NULL DEFAULT '',
  webhook_secret VARCHAR(255) NOT NULL DEFAULT '',
  sandbox      TINYINT(1) NOT NULL DEFAULT 0,
  instructions TEXT NULL,
  status       ENUM('active','disabled') NOT NULL DEFAULT 'disabled',
  created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB;

CREATE TABLE payments (
  id                 BIGINT AUTO_INCREMENT PRIMARY KEY,
  customer_id        INT NOT NULL,
  payment_method_id  INT NULL,
  provider           VARCHAR(16) NOT NULL,
  provider_ref       VARCHAR(120) NULL,
  amount             DECIMAL(16,6) NOT NULL,
  fee                DECIMAL(16,6) NOT NULL DEFAULT 0,
  status             ENUM('pending','paid','failed','cancelled') NOT NULL DEFAULT 'pending',
  note               VARCHAR(255) NOT NULL DEFAULT '',
  ledger_id          BIGINT NULL,
  created_at         DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  paid_at            DATETIME NULL,
  UNIQUE KEY (provider, provider_ref),
  KEY (customer_id, created_at),
  CONSTRAINT fk_pay_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE vouchers (
  id           INT AUTO_INCREMENT PRIMARY KEY,
  code         VARCHAR(24) NOT NULL UNIQUE,
  amount       DECIMAL(16,6) NOT NULL,
  rate_plan_id INT NULL,
  tag          VARCHAR(80) NOT NULL DEFAULT '',
  used_by      INT NULL,
  used_at      DATETIME NULL,
  created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (tag),
  CONSTRAINT fk_vou_plan FOREIGN KEY (rate_plan_id) REFERENCES rate_plans(id) ON DELETE SET NULL,
  CONSTRAINT fk_vou_cust FOREIGN KEY (used_by) REFERENCES customers(id) ON DELETE SET NULL
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- calls
ALTER TABLE cdrs
  ADD COLUMN destination VARCHAR(80) NOT NULL DEFAULT '' AFTER prefix,
  ADD COLUMN reason VARCHAR(200) NOT NULL DEFAULT '' AFTER attempts,
  ADD COLUMN rate_plan_id INT NULL AFTER reason,
  MODIFY disposition ENUM('ANSWERED','NO ANSWER','BUSY','FAILED','CONGESTION','CANCEL','NO CREDIT','NO ROUTE','BLOCKED','ON-NET') NOT NULL;

CREATE TABLE cdr_attempts (
  id          BIGINT AUTO_INCREMENT PRIMARY KEY,
  uniqueid    VARCHAR(64) NOT NULL,
  seq         INT NOT NULL,
  carrier_id  INT NULL,
  started_at  DATETIME NOT NULL,
  seconds     INT NOT NULL DEFAULT 0,
  dial_status VARCHAR(20) NOT NULL DEFAULT '',
  sip_code    INT NULL,
  hangup_cause INT NULL,
  note        VARCHAR(200) NOT NULL DEFAULT '',
  KEY (uniqueid),
  KEY (carrier_id, started_at),
  KEY (started_at)
) ENGINE=InnoDB;

CREATE TABLE cdrs_archive LIKE cdrs;

-- ---------------------------------------------------------------- system
CREATE TABLE email_templates (
  k        VARCHAR(40) PRIMARY KEY,
  subject  VARCHAR(200) NOT NULL,
  body     TEXT NOT NULL,
  enabled  TINYINT(1) NOT NULL DEFAULT 1
) ENGINE=InnoDB;

CREATE TABLE alarms (
  id              INT AUTO_INCREMENT PRIMARY KEY,
  kind            ENUM('asr_below','acd_below','no_calls','carrier_failures','carrier_balance','failed_logins') NOT NULL,
  period_minutes  INT NOT NULL DEFAULT 60,
  threshold       DECIMAL(16,6) NOT NULL DEFAULT 0,
  min_calls       INT NOT NULL DEFAULT 20,
  carrier_id      INT NULL,
  email           VARCHAR(200) NOT NULL DEFAULT '',
  telegram_chat_id VARCHAR(32) NOT NULL DEFAULT '',
  status          ENUM('active','disabled') NOT NULL DEFAULT 'active',
  last_checked_at DATETIME NULL,
  last_fired_at   DATETIME NULL,
  last_value      VARCHAR(80) NOT NULL DEFAULT '',
  created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  CONSTRAINT fk_alarm_carrier FOREIGN KEY (carrier_id) REFERENCES carriers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE notifications (
  id          BIGINT AUTO_INCREMENT PRIMARY KEY,
  channel     ENUM('email','telegram') NOT NULL,
  recipient   VARCHAR(200) NOT NULL,
  subject     VARCHAR(200) NOT NULL DEFAULT '',
  status      ENUM('sent','failed') NOT NULL,
  error       VARCHAR(255) NOT NULL DEFAULT '',
  created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (created_at)
) ENGINE=InnoDB;

INSERT INTO email_templates (k, subject, body) VALUES
  ('low_balance', 'Your balance is low', 'Hello {name},\n\nYour balance is now {balance}. Top up to keep calling without interruption.\n\n{company}'),
  ('topup', 'Payment received: {amount}', 'Hello {name},\n\nWe added {amount} to your account. Your balance is now {balance}.\n\n{company}'),
  ('welcome', 'Your account is ready', 'Hello {name},\n\nYour account with {company} is ready. Sign in at {portal_url} with this email address.\n\n{company}'),
  ('alarm', 'Alert: {alarm}', 'Alert from {company}:\n\n{alarm}\n\nValue: {value}\nTime: {time}');

INSERT INTO settings (k, v) VALUES
  ('cdr_archive_days', '90'),
  ('backup_hour', '3'),
  ('backup_keep', '7'),
  ('smtp_host', ''),
  ('smtp_port', '587'),
  ('smtp_user', ''),
  ('smtp_password', ''),
  ('smtp_from', ''),
  ('smtp_security', 'starttls'),
  ('telegram_bot_token', ''),
  ('portal_url', ''),
  ('invoice_prefix', 'INV-'),
  ('invoice_next', '1'),
  ('company_address', ''),
  ('default_low_balance_alert', '1');
