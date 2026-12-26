-- Any Call Switch v0.4: STIR/SHAKEN signing, abuse reports, account deletion requests.

-- signing keys: the private key is stored encrypted (AES-256-GCM, key file in the data directory)
CREATE TABLE stir_keys (
  id          INT AUTO_INCREMENT PRIMARY KEY,
  name        VARCHAR(80)  NOT NULL,
  alg         VARCHAR(10)  NOT NULL DEFAULT 'ES256',
  enc_key     BLOB         NOT NULL,
  public_pem  TEXT         NOT NULL,
  spki_fp     CHAR(64)     NOT NULL,
  source      ENUM('generated','uploaded') NOT NULL DEFAULT 'generated',
  status      ENUM('live','superseded') NOT NULL DEFAULT 'superseded',
  created_by  VARCHAR(60)  NOT NULL DEFAULT '',
  created_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (spki_fp)
) ENGINE=InnoDB;

-- certificates: the signing certificate this switch announces (x5u) and trusted CA certificates
CREATE TABLE stir_certs (
  id           INT AUTO_INCREMENT PRIMARY KEY,
  name         VARCHAR(80)  NOT NULL,
  role         ENUM('signing','ca') NOT NULL DEFAULT 'signing',
  pem          MEDIUMTEXT   NOT NULL,
  common_name  VARCHAR(255) NOT NULL DEFAULT '',
  issuer       VARCHAR(255) NOT NULL DEFAULT '',
  serial       VARCHAR(80)  NOT NULL DEFAULT '',
  not_before   DATETIME     NULL,
  not_after    DATETIME     NULL,
  fingerprint  CHAR(64)     NOT NULL,
  spki_fp      CHAR(64)     NOT NULL DEFAULT '',
  x5u_url      VARCHAR(500) NOT NULL DEFAULT '',
  status       ENUM('staged','active','retired') NOT NULL DEFAULT 'staged',
  created_at   DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (fingerprint)
) ENGINE=InnoDB;

-- signing numbers (TNs) with their attestation level and an optional certificate override
CREATE TABLE stir_tns (
  id           INT AUTO_INCREMENT PRIMARY KEY,
  tn           VARCHAR(20)  NOT NULL,
  customer_id  INT NULL,
  attest       ENUM('A','B','C') NOT NULL DEFAULT 'A',
  cert_id      INT NULL,
  note         VARCHAR(160) NOT NULL DEFAULT '',
  created_at   DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (tn),
  KEY (customer_id),
  CONSTRAINT fk_stirtn_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE SET NULL,
  CONSTRAINT fk_stirtn_cert FOREIGN KEY (cert_id) REFERENCES stir_certs(id) ON DELETE SET NULL
) ENGINE=InnoDB;

-- which trunks get a signed Identity header
CREATE TABLE stir_trunks (
  carrier_id  INT PRIMARY KEY,
  sign        TINYINT(1) NOT NULL DEFAULT 0,
  updated_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  CONSTRAINT fk_stirtrunk_carrier FOREIGN KEY (carrier_id) REFERENCES carriers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- one row per signed (or refused) outbound attempt, kept 30 days
CREATE TABLE stir_sign_log (
  id           BIGINT AUTO_INCREMENT PRIMARY KEY,
  at           DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  uniqueid     VARCHAR(64)  NOT NULL DEFAULT '',
  customer_id  INT NULL,
  carrier_id   INT NULL,
  orig         VARCHAR(20)  NOT NULL DEFAULT '',
  dest         VARCHAR(20)  NOT NULL DEFAULT '',
  attest       CHAR(1)      NOT NULL DEFAULT '',
  cert_id      INT NULL,
  signed       TINYINT(1)   NOT NULL DEFAULT 0,
  note         VARCHAR(200) NOT NULL DEFAULT '',
  KEY (at),
  KEY (carrier_id, at)
) ENGINE=InnoDB;

-- results of the Identity Verification tool (and inbound verification later)
CREATE TABLE stir_verifications (
  id          BIGINT AUTO_INCREMENT PRIMARY KEY,
  at          DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  source      ENUM('tool','inbound') NOT NULL DEFAULT 'tool',
  orig        VARCHAR(20)  NOT NULL DEFAULT '',
  dest        VARCHAR(20)  NOT NULL DEFAULT '',
  attest      CHAR(1)      NOT NULL DEFAULT '',
  x5u         VARCHAR(500) NOT NULL DEFAULT '',
  result      ENUM('pass','fail') NOT NULL,
  detail      TEXT         NOT NULL,
  by_user     VARCHAR(60)  NOT NULL DEFAULT '',
  KEY (at)
) ENGINE=InnoDB;

-- abuse reports from the public form
CREATE TABLE abuse_reports (
  id           INT AUTO_INCREMENT PRIMARY KEY,
  created_at   DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  name         VARCHAR(120) NOT NULL DEFAULT '',
  email        VARCHAR(160) NOT NULL DEFAULT '',
  category     ENUM('robocall','spam','fraud','spoofing','harassment','other') NOT NULL DEFAULT 'other',
  number       VARCHAR(40)  NOT NULL DEFAULT '',
  called_number VARCHAR(40) NOT NULL DEFAULT '',
  call_time    VARCHAR(60)  NOT NULL DEFAULT '',
  details      TEXT         NOT NULL,
  ip           VARCHAR(45)  NOT NULL DEFAULT '',
  status       ENUM('new','investigating','resolved','rejected') NOT NULL DEFAULT 'new',
  customer_id  INT NULL,
  notes        TEXT         NOT NULL,
  handled_by   VARCHAR(60)  NOT NULL DEFAULT '',
  handled_at   DATETIME     NULL,
  KEY (status, created_at),
  CONSTRAINT fk_abuse_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE SET NULL
) ENGINE=InnoDB;

-- customers asking to delete their account
CREATE TABLE deletion_requests (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  customer_id   INT NOT NULL,
  reason        TEXT         NOT NULL,
  status        ENUM('pending','approved','rejected','cancelled') NOT NULL DEFAULT 'pending',
  ip            VARCHAR(45)  NOT NULL DEFAULT '',
  created_at    DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  decided_at    DATETIME     NULL,
  decided_by    VARCHAR(60)  NOT NULL DEFAULT '',
  decision_note VARCHAR(255) NOT NULL DEFAULT '',
  KEY (status, created_at),
  KEY (customer_id),
  CONSTRAINT fk_delreq_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

INSERT IGNORE INTO settings (k, v) VALUES
  ('stir_enabled', '0'),
  ('stir_unknown_attest', 'B'),
  ('stir_us_only', '1'),
  ('stir_alert_email', '');
