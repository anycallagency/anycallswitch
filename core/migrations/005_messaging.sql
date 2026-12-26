-- Any Call Switch v0.3: SMS and eSIM.

-- ---------------------------------------------------------------- SMS providers and routes
-- A provider is any SMS gateway with an HTTP API. The admin fills in the request template;
-- {to} {from} {text} {ref} are replaced for each message.
CREATE TABLE sms_providers (
  id                INT AUTO_INCREMENT PRIMARY KEY,
  name              VARCHAR(80) NOT NULL UNIQUE,
  kind              ENUM('http') NOT NULL DEFAULT 'http',
  method            ENUM('POST','GET') NOT NULL DEFAULT 'POST',
  url               VARCHAR(500) NOT NULL,
  content_type      ENUM('form','json') NOT NULL DEFAULT 'form',
  body_template     TEXT NULL,
  headers           TEXT NULL,
  auth_header       VARCHAR(80) NOT NULL DEFAULT '',
  auth_value        VARCHAR(500) NOT NULL DEFAULT '',
  success_contains  VARCHAR(120) NOT NULL DEFAULT '',
  id_path           VARCHAR(120) NOT NULL DEFAULT '',
  cost              DECIMAL(16,6) NOT NULL DEFAULT 0,
  max_per_second    INT NOT NULL DEFAULT 10,
  webhook_token     VARCHAR(40) NOT NULL DEFAULT '',
  dlr_id_field      VARCHAR(60) NOT NULL DEFAULT 'id',
  dlr_status_field  VARCHAR(60) NOT NULL DEFAULT 'status',
  dlr_delivered     VARCHAR(120) NOT NULL DEFAULT 'delivered,DELIVRD',
  dlr_failed        VARCHAR(120) NOT NULL DEFAULT 'failed,undelivered,UNDELIV,REJECTD,EXPIRED',
  in_from_field     VARCHAR(60) NOT NULL DEFAULT 'from',
  in_to_field       VARCHAR(60) NOT NULL DEFAULT 'to',
  in_text_field     VARCHAR(60) NOT NULL DEFAULT 'text',
  in_id_field       VARCHAR(60) NOT NULL DEFAULT 'id',
  status            ENUM('active','disabled') NOT NULL DEFAULT 'active',
  created_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (webhook_token)
) ENGINE=InnoDB;

-- Routes: the longest matching prefix picks the provider. An empty prefix is the default route.
CREATE TABLE sms_routes (
  id          INT AUTO_INCREMENT PRIMARY KEY,
  prefix      VARCHAR(16) NOT NULL DEFAULT '',
  provider_id INT NOT NULL,
  UNIQUE KEY (prefix),
  CONSTRAINT fk_smsr_prov FOREIGN KEY (provider_id) REFERENCES sms_providers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- SMS prices (per message part)
CREATE TABLE sms_prices (
  id       INT AUTO_INCREMENT PRIMARY KEY,
  prefix   VARCHAR(16) NOT NULL UNIQUE,
  country  VARCHAR(80) NOT NULL DEFAULT '',
  price    DECIMAL(16,6) NOT NULL
) ENGINE=InnoDB;




CREATE TABLE sms_optouts (
  id         INT AUTO_INCREMENT PRIMARY KEY,
  number     VARCHAR(20) NOT NULL UNIQUE,
  source     ENUM('stop','staff','customer') NOT NULL DEFAULT 'staff',
  note       VARCHAR(160) NOT NULL DEFAULT '',
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- messages


CREATE TABLE sms_messages (
  id            BIGINT AUTO_INCREMENT PRIMARY KEY,
  customer_id   INT NULL,
  direction     ENUM('out','in') NOT NULL DEFAULT 'out',
  sender        VARCHAR(20) NOT NULL DEFAULT '',
  recipient     VARCHAR(20) NOT NULL,
  body          TEXT NOT NULL,
  encoding      ENUM('gsm','ucs2') NOT NULL DEFAULT 'gsm',
  parts         INT NOT NULL DEFAULT 1,
  status        ENUM('queued','sending','sent','delivered','failed','received') NOT NULL DEFAULT 'queued',
  provider_id   INT NULL,
  provider_ref  VARCHAR(120) NOT NULL DEFAULT '',
  attempts      INT NOT NULL DEFAULT 0,
  next_try_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  price         DECIMAL(16,6) NOT NULL DEFAULT 0,
  cost          DECIMAL(16,6) NOT NULL DEFAULT 0,
  refunded      TINYINT(1) NOT NULL DEFAULT 0,
  error         VARCHAR(255) NOT NULL DEFAULT '',
  created_by    VARCHAR(64) NOT NULL DEFAULT '',
  created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  sent_at       DATETIME NULL,
  done_at       DATETIME NULL,
  KEY (status, next_try_at),
  KEY (customer_id, direction, id),
  KEY (provider_id, provider_ref),
  KEY (created_at),
  CONSTRAINT fk_smsm_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE SET NULL,
  CONSTRAINT fk_smsm_prov FOREIGN KEY (provider_id) REFERENCES sms_providers(id) ON DELETE SET NULL
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- eSIM
CREATE TABLE esim_providers (
  id             INT AUTO_INCREMENT PRIMARY KEY,
  name           VARCHAR(80) NOT NULL UNIQUE,
  kind           ENUM('manual','http') NOT NULL DEFAULT 'manual',
  order_url      VARCHAR(500) NOT NULL DEFAULT '',
  method         ENUM('POST','GET') NOT NULL DEFAULT 'POST',
  content_type   ENUM('json','form') NOT NULL DEFAULT 'json',
  body_template  TEXT NULL,
  headers        TEXT NULL,
  auth_header    VARCHAR(80) NOT NULL DEFAULT '',
  auth_value     VARCHAR(500) NOT NULL DEFAULT '',
  path_order_id  VARCHAR(120) NOT NULL DEFAULT '',
  path_iccid     VARCHAR(120) NOT NULL DEFAULT '',
  path_lpa       VARCHAR(120) NOT NULL DEFAULT '',
  path_qr_url    VARCHAR(120) NOT NULL DEFAULT '',
  status_url     VARCHAR(500) NOT NULL DEFAULT '',
  status         ENUM('active','disabled') NOT NULL DEFAULT 'active',
  created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB;

CREATE TABLE esim_packages (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  provider_id   INT NOT NULL,
  name          VARCHAR(120) NOT NULL,
  region        VARCHAR(80) NOT NULL DEFAULT '',
  countries     VARCHAR(255) NOT NULL DEFAULT '',
  data_mb       INT NOT NULL DEFAULT 0,
  days          INT NOT NULL DEFAULT 30,
  provider_code VARCHAR(80) NOT NULL DEFAULT '',
  cost          DECIMAL(16,6) NOT NULL DEFAULT 0,
  price         DECIMAL(16,6) NOT NULL,
  description   VARCHAR(255) NOT NULL DEFAULT '',
  status        ENUM('active','disabled') NOT NULL DEFAULT 'active',
  created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  CONSTRAINT fk_esp_prov FOREIGN KEY (provider_id) REFERENCES esim_providers(id) ON DELETE RESTRICT
) ENGINE=InnoDB;

CREATE TABLE esim_stock (
  id          INT AUTO_INCREMENT PRIMARY KEY,
  package_id  INT NOT NULL,
  iccid       VARCHAR(32) NOT NULL DEFAULT '',
  lpa         VARCHAR(255) NOT NULL,
  status      ENUM('available','sold','void') NOT NULL DEFAULT 'available',
  order_id    INT NULL,
  created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (lpa),
  KEY (package_id, status),
  CONSTRAINT fk_ess_pkg FOREIGN KEY (package_id) REFERENCES esim_packages(id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE esim_orders (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  customer_id   INT NOT NULL,
  package_id    INT NOT NULL,
  price         DECIMAL(16,6) NOT NULL,
  cost          DECIMAL(16,6) NOT NULL DEFAULT 0,
  status        ENUM('pending','ready','failed','refunded') NOT NULL DEFAULT 'pending',
  provider_ref  VARCHAR(120) NOT NULL DEFAULT '',
  iccid         VARCHAR(32) NOT NULL DEFAULT '',
  lpa           VARCHAR(255) NOT NULL DEFAULT '',
  qr_url        VARCHAR(500) NOT NULL DEFAULT '',
  error         VARCHAR(255) NOT NULL DEFAULT '',
  ledger_id     BIGINT NULL,
  created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  ready_at      DATETIME NULL,
  KEY (customer_id, id),
  KEY (status),
  CONSTRAINT fk_eso_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE,
  CONSTRAINT fk_eso_pkg FOREIGN KEY (package_id) REFERENCES esim_packages(id) ON DELETE RESTRICT
) ENGINE=InnoDB;

INSERT INTO settings (k, v) VALUES
  ('sms_enabled', '0'),
  ('esim_enabled', '0'),
  ('sms_default_sender', ''),
  ('sms_stop_words', 'STOP,UNSUBSCRIBE,STOPALL,CANCEL,END,QUIT')
ON DUPLICATE KEY UPDATE v=v;
