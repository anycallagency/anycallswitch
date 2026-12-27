-- Voice menus (IVR) for incoming numbers, their recordings, and voicemail (27 Dec 2026).

ALTER TABLE dids
  MODIFY dest_type ENUM('none','sip','forward','ip','ivr') NOT NULL DEFAULT 'none',
  ADD COLUMN IF NOT EXISTS ivr_id INT NULL,
  ADD INDEX IF NOT EXISTS idx_dids_ivr (ivr_id);

-- flow is the whole drawing as JSON (internal/ivr.Flow), saved in one piece. rev grows with every save, so
-- two people editing the same IVR cannot overwrite each other without noticing.
CREATE TABLE IF NOT EXISTS ivrs (
  id          INT AUTO_INCREMENT PRIMARY KEY,
  customer_id INT NOT NULL,
  name        VARCHAR(80) NOT NULL,
  enabled     TINYINT(1) NOT NULL DEFAULT 1,
  flow        LONGTEXT NOT NULL,
  rev         INT NOT NULL DEFAULT 1,
  created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY idx_ivrs_customer (customer_id)
) ENGINE=InnoDB;

-- Recordings a customer uploaded (text_key = '') and prompts made from text (text_key = ivr.TextKey(text)).
-- audio is 8 kHz mono 16-bit WAV. token is part of the address Asterisk fetches it from.
CREATE TABLE IF NOT EXISTS ivr_audio (
  id          INT AUTO_INCREMENT PRIMARY KEY,
  customer_id INT NOT NULL,
  name        VARCHAR(80) NOT NULL DEFAULT '',
  text_key    VARCHAR(32) NOT NULL DEFAULT '',
  text        TEXT NOT NULL,
  seconds     INT NOT NULL DEFAULT 0,
  token       VARCHAR(40) NOT NULL,
  audio       MEDIUMBLOB NOT NULL,
  created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY idx_ivr_audio_customer (customer_id, text_key)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS voicemails (
  id          INT AUTO_INCREMENT PRIMARY KEY,
  customer_id INT NOT NULL,
  ivr_id      INT NULL,
  did_id      INT NULL,
  number      VARCHAR(32) NOT NULL DEFAULT '',
  caller      VARCHAR(40) NOT NULL DEFAULT '',
  uniqueid    VARCHAR(64) NOT NULL,
  seconds     INT NOT NULL DEFAULT 0,
  audio       MEDIUMBLOB NOT NULL,
  email       VARCHAR(160) NOT NULL DEFAULT '',
  mailed_at   DATETIME NULL,
  mail_tries  INT NOT NULL DEFAULT 0,
  heard_at    DATETIME NULL,
  created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY uq_voicemails_uid (uniqueid),
  KEY idx_voicemails_customer (customer_id, created_at),
  KEY idx_voicemails_mail (mailed_at, email)
) ENGINE=InnoDB;

INSERT IGNORE INTO settings (k, v) VALUES ('voicemail_keep_days', '90');
