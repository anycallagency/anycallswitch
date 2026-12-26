-- The Any Call app (Android, iPhone, Windows) against this Switch: /api/mobile/*.php (internal/api/mobile_app*.go).
-- Sign-ins are rows of app_sessions (009_clients.sql): a random token, kept only as its sha256, so Admin > App Users
-- lists and signs out app users of this server. Nothing here is shared with any other server.

-- Push tokens a signed-in app hands over. Stored only; this server sends no pushes yet.
CREATE TABLE app_push_tokens (
  id           BIGINT AUTO_INCREMENT PRIMARY KEY,
  session_id   BIGINT NOT NULL,
  customer_id  INT NOT NULL,
  platform     ENUM('ios','android') NOT NULL,
  push_type    ENUM('voip','fcm') NOT NULL,
  token        VARCHAR(255) NOT NULL,
  env          ENUM('production','sandbox') NOT NULL DEFAULT 'production',
  bundle_id    VARCHAR(120) NOT NULL DEFAULT '',
  created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  disabled_at  DATETIME NULL,
  UNIQUE KEY (session_id),
  KEY (token(64)),
  KEY (customer_id),
  CONSTRAINT fk_apppush_sess FOREIGN KEY (session_id) REFERENCES app_sessions(id) ON DELETE CASCADE,
  CONSTRAINT fk_apppush_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- One answer per purchase key, so a retried buy (dropped connection) never charges twice.
CREATE TABLE app_idempotency (
  customer_id  INT NOT NULL,
  idem_key     VARCHAR(80) NOT NULL,
  status       SMALLINT NOT NULL,
  response     MEDIUMTEXT NOT NULL,
  created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (customer_id, idem_key),
  KEY (created_at),
  CONSTRAINT fk_appidem_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;
