-- Any Call Switch: base schema (v0.1)
-- Money is DECIMAL(16,6). Times are UTC DATETIME.

CREATE TABLE IF NOT EXISTS schema_migrations (
  version     INT PRIMARY KEY,
  applied_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- staff
CREATE TABLE admin_users (
  id                    INT AUTO_INCREMENT PRIMARY KEY,
  username              VARCHAR(64)  NOT NULL UNIQUE,
  password_hash         VARCHAR(100) NOT NULL,
  role                  ENUM('admin','manager','support') NOT NULL DEFAULT 'admin',
  must_change_password  TINYINT(1) NOT NULL DEFAULT 0,
  status                ENUM('active','disabled') NOT NULL DEFAULT 'active',
  created_at            DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  last_login_at         DATETIME NULL
) ENGINE=InnoDB;

CREATE TABLE sessions (
  token_hash  CHAR(64) PRIMARY KEY,
  user_id     INT NOT NULL,
  ip          VARCHAR(64) NOT NULL DEFAULT '',
  created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  expires_at  DATETIME NOT NULL,
  KEY (user_id),
  CONSTRAINT fk_sess_user FOREIGN KEY (user_id) REFERENCES admin_users(id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE audit_log (
  id          BIGINT AUTO_INCREMENT PRIMARY KEY,
  user_id     INT NULL,
  username    VARCHAR(64) NOT NULL DEFAULT '',
  action      VARCHAR(64) NOT NULL,
  target      VARCHAR(128) NOT NULL DEFAULT '',
  detail      TEXT NULL,
  ip          VARCHAR(64) NOT NULL DEFAULT '',
  created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (created_at)
) ENGINE=InnoDB;

CREATE TABLE settings (
  k  VARCHAR(64) PRIMARY KEY,
  v  TEXT NOT NULL
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- routing
CREATE TABLE carriers (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  name          VARCHAR(80)  NOT NULL,
  host          VARCHAR(255) NOT NULL,
  port          INT NOT NULL DEFAULT 5060,
  transport     ENUM('udp','tcp') NOT NULL DEFAULT 'udp',
  username      VARCHAR(80)  NOT NULL DEFAULT '',
  secret        VARCHAR(128) NOT NULL DEFAULT '',
  tech_prefix   VARCHAR(20)  NOT NULL DEFAULT '',
  strip_digits  INT NOT NULL DEFAULT 0,
  max_channels  INT NOT NULL DEFAULT 0,
  codecs        VARCHAR(80)  NOT NULL DEFAULT 'ulaw,alaw',
  status        ENUM('active','disabled') NOT NULL DEFAULT 'active',
  created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB;

CREATE TABLE carrier_rates (
  id            BIGINT AUTO_INCREMENT PRIMARY KEY,
  carrier_id    INT NOT NULL,
  prefix        VARCHAR(20) NOT NULL,
  description   VARCHAR(80) NOT NULL DEFAULT '',
  rate          DECIMAL(16,6) NOT NULL,
  increment     INT NOT NULL DEFAULT 60,
  min_seconds   INT NOT NULL DEFAULT 0,
  UNIQUE KEY (carrier_id, prefix),
  CONSTRAINT fk_crate_carrier FOREIGN KEY (carrier_id) REFERENCES carriers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE route_groups (
  id          INT AUTO_INCREMENT PRIMARY KEY,
  name        VARCHAR(80) NOT NULL,
  mode        ENUM('priority','lcr') NOT NULL DEFAULT 'priority',
  created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB;

CREATE TABLE route_group_carriers (
  route_group_id  INT NOT NULL,
  carrier_id      INT NOT NULL,
  priority        INT NOT NULL DEFAULT 1,
  PRIMARY KEY (route_group_id, carrier_id),
  CONSTRAINT fk_rgc_group FOREIGN KEY (route_group_id) REFERENCES route_groups(id) ON DELETE CASCADE,
  CONSTRAINT fk_rgc_carrier FOREIGN KEY (carrier_id) REFERENCES carriers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- selling
CREATE TABLE rate_plans (
  id              INT AUTO_INCREMENT PRIMARY KEY,
  name            VARCHAR(80) NOT NULL,
  route_group_id  INT NULL,
  created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  CONSTRAINT fk_plan_rg FOREIGN KEY (route_group_id) REFERENCES route_groups(id) ON DELETE SET NULL
) ENGINE=InnoDB;

CREATE TABLE rates (
  id            BIGINT AUTO_INCREMENT PRIMARY KEY,
  plan_id       INT NOT NULL,
  prefix        VARCHAR(20) NOT NULL,
  description   VARCHAR(80) NOT NULL DEFAULT '',
  rate          DECIMAL(16,6) NOT NULL,
  connect_fee   DECIMAL(16,6) NOT NULL DEFAULT 0,
  increment     INT NOT NULL DEFAULT 60,
  min_seconds   INT NOT NULL DEFAULT 0,
  UNIQUE KEY (plan_id, prefix),
  CONSTRAINT fk_rate_plan FOREIGN KEY (plan_id) REFERENCES rate_plans(id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE customers (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  name          VARCHAR(120) NOT NULL,
  email         VARCHAR(160) NOT NULL DEFAULT '',
  company       VARCHAR(160) NOT NULL DEFAULT '',
  billing       ENUM('prepaid','postpaid') NOT NULL DEFAULT 'prepaid',
  balance       DECIMAL(16,6) NOT NULL DEFAULT 0,
  credit_limit  DECIMAL(16,6) NOT NULL DEFAULT 0,
  currency      CHAR(3) NOT NULL DEFAULT 'USD',
  rate_plan_id  INT NULL,
  max_channels  INT NOT NULL DEFAULT 0,
  status        ENUM('active','suspended') NOT NULL DEFAULT 'active',
  created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  CONSTRAINT fk_cust_plan FOREIGN KEY (rate_plan_id) REFERENCES rate_plans(id) ON DELETE SET NULL
) ENGINE=InnoDB;

CREATE TABLE sip_accounts (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  customer_id   INT NOT NULL,
  username      VARCHAR(40) NOT NULL UNIQUE,
  secret        VARCHAR(64) NOT NULL DEFAULT '',
  auth_type     ENUM('password','ip') NOT NULL DEFAULT 'password',
  ip_allow      VARCHAR(255) NOT NULL DEFAULT '',
  callerid      VARCHAR(40) NOT NULL DEFAULT '',
  max_channels  INT NOT NULL DEFAULT 0,
  codecs        VARCHAR(80) NOT NULL DEFAULT 'ulaw,alaw',
  status        ENUM('active','disabled') NOT NULL DEFAULT 'active',
  created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (customer_id),
  CONSTRAINT fk_sip_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE ledger (
  id             BIGINT AUTO_INCREMENT PRIMARY KEY,
  customer_id    INT NOT NULL,
  kind           ENUM('topup','adjust','refund','charge') NOT NULL,
  amount         DECIMAL(16,6) NOT NULL,
  balance_after  DECIMAL(16,6) NOT NULL,
  note           VARCHAR(255) NOT NULL DEFAULT '',
  created_by     VARCHAR(64) NOT NULL DEFAULT '',
  created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (customer_id, created_at),
  CONSTRAINT fk_ledger_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- calls
CREATE TABLE cdrs (
  id              BIGINT AUTO_INCREMENT PRIMARY KEY,
  uniqueid        VARCHAR(64) NOT NULL,
  started_at      DATETIME NOT NULL,
  answered_at     DATETIME NULL,
  ended_at        DATETIME NOT NULL,
  customer_id     INT NULL,
  sip_account_id  INT NULL,
  src             VARCHAR(40) NOT NULL DEFAULT '',
  dst             VARCHAR(40) NOT NULL DEFAULT '',
  carrier_id      INT NULL,
  prefix          VARCHAR(20) NOT NULL DEFAULT '',
  duration        INT NOT NULL DEFAULT 0,
  billsec         INT NOT NULL DEFAULT 0,
  disposition     ENUM('ANSWERED','NO ANSWER','BUSY','FAILED','CONGESTION','CANCEL','NO CREDIT','NO ROUTE') NOT NULL,
  sip_code        INT NULL,
  hangup_cause    INT NULL,
  hangup_side     ENUM('caller','callee','system','') NOT NULL DEFAULT '',
  attempts        INT NOT NULL DEFAULT 0,
  sell_rate       DECIMAL(16,6) NOT NULL DEFAULT 0,
  buy_rate        DECIMAL(16,6) NOT NULL DEFAULT 0,
  charge          DECIMAL(16,6) NOT NULL DEFAULT 0,
  cost            DECIMAL(16,6) NOT NULL DEFAULT 0,
  KEY (started_at),
  KEY (customer_id, started_at),
  KEY (carrier_id, started_at)
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- Asterisk realtime (PJSIP, written by the core)
CREATE TABLE ps_endpoints (
  id                 VARCHAR(40) PRIMARY KEY,
  transport          VARCHAR(40) NULL,
  aors               VARCHAR(200) NULL,
  auth               VARCHAR(40) NULL,
  outbound_auth      VARCHAR(40) NULL,
  context            VARCHAR(40) NULL,
  disallow           VARCHAR(200) NULL,
  allow              VARCHAR(200) NULL,
  direct_media       ENUM('yes','no') NULL,
  rtp_symmetric      ENUM('yes','no') NULL,
  force_rport        ENUM('yes','no') NULL,
  rewrite_contact    ENUM('yes','no') NULL,
  callerid           VARCHAR(80) NULL,
  from_user          VARCHAR(80) NULL,
  from_domain        VARCHAR(255) NULL,
  send_rpid          ENUM('yes','no') NULL,
  trust_id_inbound   ENUM('yes','no') NULL,
  identify_by        VARCHAR(80) NULL,
  device_state_busy_at INT NULL
) ENGINE=InnoDB;

CREATE TABLE ps_auths (
  id         VARCHAR(40) PRIMARY KEY,
  auth_type  ENUM('userpass','md5') NULL,
  username   VARCHAR(80) NULL,
  password   VARCHAR(80) NULL,
  realm      VARCHAR(80) NULL
) ENGINE=InnoDB;

CREATE TABLE ps_aors (
  id                  VARCHAR(40) PRIMARY KEY,
  contact             VARCHAR(255) NULL,
  max_contacts        INT NULL,
  remove_existing     ENUM('yes','no') NULL,
  qualify_frequency   INT NULL,
  default_expiration  INT NULL
) ENGINE=InnoDB;

CREATE TABLE ps_endpoint_id_ips (
  id        VARCHAR(40) PRIMARY KEY,
  endpoint  VARCHAR(40) NULL,
  `match`   VARCHAR(255) NULL,
  KEY (endpoint)
) ENGINE=InnoDB;

INSERT INTO settings (k, v) VALUES
  ('company_name', 'Any Call Switch'),
  ('failover_sip_codes', '403,404,408,480,500,502,503'),
  ('max_call_seconds', '7200'),
  ('cdr_keep_days', '365'),
  ('block_negative_margin', '1');
