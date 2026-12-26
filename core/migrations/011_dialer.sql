-- Any Call Switch v0.4: web dialer lines, AI agents (ElevenLabs), contact lists, P1 (press-1) campaigns, AI call log.

-- Browser (WebRTC) line for a SIP account. The browser signs in as endpoint "web-<username>"
-- with its own password, so the SIP account's real password never reaches a browser.
CREATE TABLE webrtc_lines (
  sip_account_id INT PRIMARY KEY,
  endpoint       VARCHAR(40) NOT NULL,
  secret         VARCHAR(64) NOT NULL,
  created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  last_used_at   DATETIME NULL,
  UNIQUE KEY (endpoint)
) ENGINE=InnoDB;

-- Asterisk reads these from the realtime endpoint row (webrtc=yes turns on ICE, DTLS, AVPF and rtcp-mux).
ALTER TABLE ps_endpoints
  ADD COLUMN IF NOT EXISTS webrtc ENUM('yes','no') NULL,
  ADD COLUMN IF NOT EXISTS dtls_auto_generate_cert ENUM('yes','no') NULL;

CREATE TABLE ai_agents (
  id              INT AUTO_INCREMENT PRIMARY KEY,
  customer_id     INT NULL,
  name            VARCHAR(80) NOT NULL,
  provider        VARCHAR(20) NOT NULL DEFAULT 'elevenlabs',
  remote_id       VARCHAR(80) NOT NULL DEFAULT '',
  voice_id        VARCHAR(80) NOT NULL DEFAULT '',
  voice_name      VARCHAR(80) NOT NULL DEFAULT '',
  language        VARCHAR(10) NOT NULL DEFAULT 'en',
  llm             VARCHAR(60) NOT NULL DEFAULT '',
  first_message   VARCHAR(1000) NOT NULL DEFAULT '',
  prompt          TEXT NOT NULL,
  transfer_number VARCHAR(32) NOT NULL DEFAULT '',
  max_seconds     INT NOT NULL DEFAULT 600,
  sell_per_min    DECIMAL(16,6) NOT NULL DEFAULT 0,
  cost_per_min    DECIMAL(16,6) NOT NULL DEFAULT 0,
  sip_uri         VARCHAR(200) NOT NULL DEFAULT '',
  status          ENUM('enabled','disabled') NOT NULL DEFAULT 'enabled',
  sync_error      VARCHAR(255) NOT NULL DEFAULT '',
  synced_at       DATETIME NULL,
  calls_synced_at DATETIME NULL,
  created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (customer_id)
) ENGINE=InnoDB;

CREATE TABLE contact_lists (
  id          INT AUTO_INCREMENT PRIMARY KEY,
  customer_id INT NULL,
  name        VARCHAR(80) NOT NULL,
  description VARCHAR(255) NOT NULL DEFAULT '',
  created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (customer_id)
) ENGINE=InnoDB;

CREATE TABLE contacts (
  id         BIGINT AUTO_INCREMENT PRIMARY KEY,
  list_id    INT NOT NULL,
  number     VARCHAR(32) NOT NULL,
  name       VARCHAR(80) NOT NULL DEFAULT '',
  extra      VARCHAR(500) NOT NULL DEFAULT '',
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (list_id, number)
) ENGINE=InnoDB;

CREATE TABLE campaigns (
  id              INT AUTO_INCREMENT PRIMARY KEY,
  customer_id     INT NOT NULL,
  sip_account_id  INT NOT NULL,
  name            VARCHAR(80) NOT NULL,
  status          ENUM('draft','running','paused','stopped','done') NOT NULL DEFAULT 'draft',
  status_note     VARCHAR(255) NOT NULL DEFAULT '',
  list_id         INT NULL,
  answer_with     ENUM('ivr','ai') NOT NULL DEFAULT 'ivr',
  agent_id        INT NULL,
  message_type    ENUM('tts','audio') NOT NULL DEFAULT 'tts',
  message_text    VARCHAR(1000) NOT NULL DEFAULT '',
  voice_id        VARCHAR(80) NOT NULL DEFAULT '',
  audio           MEDIUMBLOB NULL,
  audio_name      VARCHAR(120) NOT NULL DEFAULT '',
  audio_seconds   INT NOT NULL DEFAULT 0,
  audio_token     VARCHAR(40) NOT NULL DEFAULT '',
  press1_action   ENUM('number','sip','ai','none') NOT NULL DEFAULT 'number',
  press1_target   VARCHAR(120) NOT NULL DEFAULT '',
  press1_agent_id INT NULL,
  caller_id       VARCHAR(32) NOT NULL DEFAULT '',
  cps             DECIMAL(6,2) NOT NULL DEFAULT 1,
  max_concurrent  INT NOT NULL DEFAULT 2,
  attempts        INT NOT NULL DEFAULT 1,
  retry_minutes   INT NOT NULL DEFAULT 30,
  start_at        DATETIME NULL,
  hours_from      TIME NULL,
  hours_to        TIME NULL,
  fee_per_call    DECIMAL(16,6) NOT NULL DEFAULT 0,
  started_at      DATETIME NULL,
  finished_at     DATETIME NULL,
  created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (customer_id),
  KEY (status)
) ENGINE=InnoDB;

-- One row per number in a campaign; status is the latest outcome.
CREATE TABLE campaign_calls (
  id          BIGINT AUTO_INCREMENT PRIMARY KEY,
  campaign_id INT NOT NULL,
  number      VARCHAR(32) NOT NULL,
  name        VARCHAR(80) NOT NULL DEFAULT '',
  status      ENUM('pending','dialing','answered','pressed','optout','noanswer','busy','failed','dnc','cancelled') NOT NULL DEFAULT 'pending',
  attempts    INT NOT NULL DEFAULT 0,
  dtmf        VARCHAR(10) NOT NULL DEFAULT '',
  next_at     DATETIME NULL,
  dialed_at   DATETIME NULL,
  answered_at DATETIME NULL,
  finished_at DATETIME NULL,
  billsec     INT NOT NULL DEFAULT 0,
  fee         DECIMAL(16,6) NOT NULL DEFAULT 0,
  token       VARCHAR(40) NOT NULL DEFAULT '',
  note        VARCHAR(160) NOT NULL DEFAULT '',
  UNIQUE KEY (campaign_id, number),
  KEY (campaign_id, status, next_at)
) ENGINE=InnoDB;

-- Numbers that pressed 9 (or were added by hand). customer_id 0 = every customer.
CREATE TABLE dnc_numbers (
  customer_id INT NOT NULL DEFAULT 0,
  number      VARCHAR(32) NOT NULL,
  source      VARCHAR(40) NOT NULL DEFAULT '',
  created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (customer_id, number)
) ENGINE=InnoDB;

CREATE TABLE ai_calls (
  id              BIGINT AUTO_INCREMENT PRIMARY KEY,
  agent_id        INT NULL,
  customer_id     INT NULL,
  conversation_id VARCHAR(80) NULL,
  campaign_id     INT NULL,
  direction       ENUM('in','out') NOT NULL DEFAULT 'in',
  caller          VARCHAR(40) NOT NULL DEFAULT '',
  called          VARCHAR(40) NOT NULL DEFAULT '',
  started_at      DATETIME NOT NULL,
  duration        INT NOT NULL DEFAULT 0,
  status          VARCHAR(20) NOT NULL DEFAULT '',
  cost            DECIMAL(16,6) NOT NULL DEFAULT 0,
  billed          DECIMAL(16,6) NOT NULL DEFAULT 0,
  charged         TINYINT NOT NULL DEFAULT 0,
  summary         VARCHAR(500) NOT NULL DEFAULT '',
  transcript      MEDIUMTEXT NULL,
  created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (conversation_id),
  KEY (started_at),
  KEY (customer_id, started_at)
) ENGINE=InnoDB;
