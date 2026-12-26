-- Any Call Switch v0.4: support tickets, announcements, promotions, branding, mail templates,
-- lead promo email, call recordings and system events.

-- ---------------------------------------------------------------- support tickets
CREATE TABLE tickets (
  id           INT AUTO_INCREMENT PRIMARY KEY,
  ref          VARCHAR(16)  NOT NULL,
  customer_id  INT          NOT NULL,
  subject      VARCHAR(160) NOT NULL,
  fault        ENUM('NO_AUDIO','ONE_WAY','DROPS','NO_CONNECT','QUALITY','CALLER_ID','BILLING','OTHER') NOT NULL DEFAULT 'OTHER',
  scope        ENUM('','ALL_CALLS','SINGLE_NUMBER','BY_DESTINATION') NOT NULL DEFAULT '',
  priority     ENUM('LOW','NORMAL','HIGH','URGENT') NOT NULL DEFAULT 'NORMAL',
  status       ENUM('OPEN','IN_PROGRESS','WAITING_CUSTOMER','RESOLVED','CLOSED') NOT NULL DEFAULT 'OPEN',
  numbers      VARCHAR(255) NOT NULL DEFAULT '',
  incident_at  DATETIME     NULL,
  opened_by    ENUM('customer','staff') NOT NULL DEFAULT 'customer',
  assigned_to  INT          NULL,
  created_at   DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at   DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  resolved_at  DATETIME     NULL,
  UNIQUE KEY (ref),
  KEY (status, updated_at),
  KEY (customer_id, updated_at),
  CONSTRAINT fk_ticket_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE,
  CONSTRAINT fk_ticket_admin FOREIGN KEY (assigned_to) REFERENCES admin_users(id) ON DELETE SET NULL
) ENGINE=InnoDB;

CREATE TABLE ticket_messages (
  id           BIGINT AUTO_INCREMENT PRIMARY KEY,
  ticket_id    INT          NOT NULL,
  author       ENUM('customer','staff','system') NOT NULL,
  author_name  VARCHAR(80)  NOT NULL DEFAULT '',
  body         TEXT         NOT NULL,
  internal     TINYINT(1)   NOT NULL DEFAULT 0,
  created_at   DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (ticket_id, id),
  CONSTRAINT fk_tmsg_ticket FOREIGN KEY (ticket_id) REFERENCES tickets(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- announcements
CREATE TABLE announcements (
  id          INT AUTO_INCREMENT PRIMARY KEY,
  title       VARCHAR(120) NOT NULL,
  message     TEXT         NOT NULL,
  tone        ENUM('info','success','warning') NOT NULL DEFAULT 'info',
  link_url    VARCHAR(255) NOT NULL DEFAULT '',
  link_label  VARCHAR(60)  NOT NULL DEFAULT '',
  audience    ENUM('customers','resellers','all') NOT NULL DEFAULT 'customers',
  status      ENUM('active','archived') NOT NULL DEFAULT 'active',
  pinned      TINYINT(1)   NOT NULL DEFAULT 0,
  starts_at   DATE         NULL,
  ends_at     DATE         NULL,
  created_by  VARCHAR(64)  NOT NULL DEFAULT '',
  created_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (status)
) ENGINE=InnoDB;

CREATE TABLE announcement_reads (
  announcement_id  INT NOT NULL,
  customer_id      INT NOT NULL,
  read_at          DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (announcement_id, customer_id),
  CONSTRAINT fk_aread_ann FOREIGN KEY (announcement_id) REFERENCES announcements(id) ON DELETE CASCADE,
  CONSTRAINT fk_aread_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- promotions
CREATE TABLE promo_codes (
  id             INT AUTO_INCREMENT PRIMARY KEY,
  code           VARCHAR(32)   NOT NULL,
  label          VARCHAR(120)  NOT NULL DEFAULT '',
  bonus_credit   DECIMAL(16,6) NOT NULL DEFAULT 0,
  max_uses       INT           NOT NULL DEFAULT 0,
  active         TINYINT(1)    NOT NULL DEFAULT 1,
  expires_on     DATE          NULL,
  created_at     DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (code)
) ENGINE=InnoDB;

CREATE TABLE promo_redemptions (
  id           BIGINT AUTO_INCREMENT PRIMARY KEY,
  promo_id     INT           NOT NULL,
  customer_id  INT           NOT NULL,
  amount       DECIMAL(16,6) NOT NULL DEFAULT 0,
  ip           VARCHAR(64)   NOT NULL DEFAULT '',
  created_at   DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (promo_id, customer_id),
  KEY (customer_id),
  CONSTRAINT fk_promo_red_code FOREIGN KEY (promo_id) REFERENCES promo_codes(id) ON DELETE CASCADE,
  CONSTRAINT fk_promo_red_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- customers who already got the signup bonus (one row each, so it is never paid twice)
CREATE TABLE signup_bonus_paid (
  customer_id  INT           NOT NULL PRIMARY KEY,
  amount       DECIMAL(16,6) NOT NULL,
  created_at   DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
  CONSTRAINT fk_sbonus_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- email templates: shipped defaults and revisions
ALTER TABLE email_templates ADD COLUMN updated_at DATETIME NULL;

-- promo templates for sales leads live apart, so the system list (/api/email-templates) keeps only system mail
CREATE TABLE lead_templates (
  k          VARCHAR(40) PRIMARY KEY,
  subject    VARCHAR(200) NOT NULL,
  body       TEXT NOT NULL,
  enabled    TINYINT(1) NOT NULL DEFAULT 1,
  updated_at DATETIME NULL
) ENGINE=InnoDB;

INSERT INTO email_templates (k, subject, body) VALUES
  ('ticket_reply', 'Re: {ref} {subject}', 'Hello {name},\n\nWe replied to your support ticket {ref}:\n\n{message}\n\nReply in your portal: {portal_url}\n\n{company}'),
  ('ticket_status', 'Ticket {ref} is now {status}', 'Hello {name},\n\nYour support ticket {ref} ({subject}) is now {status}.\n\nSee it in your portal: {portal_url}\n\n{company}'),
  ('ticket_new_staff', '{event} {ref}: {subject}', '{event} from {name}\nProblem: {fault}\nPriority: {priority}\n\n{message}');
INSERT INTO lead_templates (k, subject, body) VALUES
  ('lead_intro', 'Wholesale voice routes from {company}', 'Hello {name},\n\nWe run a voice switch with direct routes and clear per-minute prices. Ask us for a test account and a rate sheet.\n\n{company}\n{portal_url}');

CREATE TABLE email_template_defaults (
  k        VARCHAR(40) PRIMARY KEY,
  subject  VARCHAR(200) NOT NULL,
  body     TEXT NOT NULL
) ENGINE=InnoDB;
INSERT INTO email_template_defaults (k, subject, body) SELECT k, subject, body FROM email_templates;
INSERT INTO email_template_defaults (k, subject, body) SELECT k, subject, body FROM lead_templates;

-- every template, system and lead, for reading
CREATE VIEW all_email_templates AS
  SELECT k, subject, body, enabled, 'system' AS kind, updated_at FROM email_templates
  UNION ALL SELECT k, subject, body, enabled, 'lead' AS kind, updated_at FROM lead_templates;

CREATE TABLE email_template_revisions (
  id          BIGINT AUTO_INCREMENT PRIMARY KEY,
  k           VARCHAR(40)  NOT NULL,
  subject     VARCHAR(200) NOT NULL,
  body        TEXT         NOT NULL,
  enabled     TINYINT(1)   NOT NULL DEFAULT 1,
  saved_by    VARCHAR(64)  NOT NULL DEFAULT '',
  created_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (k, id)
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- lead promo email
CREATE TABLE leads (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  email         VARCHAR(160) NOT NULL,
  name          VARCHAR(120) NOT NULL DEFAULT '',
  company       VARCHAR(160) NOT NULL DEFAULT '',
  source        VARCHAR(60)  NOT NULL DEFAULT '',
  status        ENUM('new','sent','failed','unsubscribed') NOT NULL DEFAULT 'new',
  sends         INT          NOT NULL DEFAULT 0,
  last_sent_at  DATETIME     NULL,
  created_at    DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (email),
  KEY (status)
) ENGINE=InnoDB;

CREATE TABLE lead_sends (
  id          BIGINT AUTO_INCREMENT PRIMARY KEY,
  lead_id     INT          NULL,
  email       VARCHAR(160) NOT NULL,
  template    VARCHAR(40)  NOT NULL,
  subject     VARCHAR(200) NOT NULL DEFAULT '',
  status      ENUM('queued','sent','failed','skipped') NOT NULL DEFAULT 'queued',
  error       VARCHAR(255) NOT NULL DEFAULT '',
  queued_by   VARCHAR(64)  NOT NULL DEFAULT '',
  created_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  sent_at     DATETIME     NULL,
  KEY (status, id),
  KEY (created_at),
  CONSTRAINT fk_lsend_lead FOREIGN KEY (lead_id) REFERENCES leads(id) ON DELETE SET NULL
) ENGINE=InnoDB;

CREATE TABLE lead_suppress (
  email       VARCHAR(160) NOT NULL PRIMARY KEY,
  reason      ENUM('unsubscribed','bounced','manual') NOT NULL DEFAULT 'manual',
  created_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- call recordings
CREATE TABLE recordings (
  id              BIGINT AUTO_INCREMENT PRIMARY KEY,
  uniqueid        VARCHAR(64)  NOT NULL,
  customer_id     INT          NULL,
  sip_account_id  INT          NULL,
  src             VARCHAR(40)  NOT NULL DEFAULT '',
  dst             VARCHAR(40)  NOT NULL DEFAULT '',
  file            VARCHAR(255) NOT NULL,
  bytes           BIGINT       NOT NULL DEFAULT 0,
  billsec         INT          NOT NULL DEFAULT 0,
  disposition     VARCHAR(16)  NOT NULL DEFAULT '',
  checked         TINYINT(1)   NOT NULL DEFAULT 0,
  created_at      DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (uniqueid),
  KEY (created_at),
  KEY (customer_id, created_at),
  KEY (checked, created_at)
) ENGINE=InnoDB;

-- per-customer override of the global recording switch
CREATE TABLE recording_overrides (
  customer_id  INT NOT NULL PRIMARY KEY,
  mode         ENUM('on','off') NOT NULL,
  CONSTRAINT fk_recov_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- system events
CREATE TABLE system_events (
  id          BIGINT AUTO_INCREMENT PRIMARY KEY,
  severity    ENUM('info','warning','critical') NOT NULL DEFAULT 'info',
  scope       VARCHAR(40)  NOT NULL,
  message     VARCHAR(500) NOT NULL,
  created_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (created_at),
  KEY (severity, created_at)
) ENGINE=InnoDB;

INSERT INTO settings (k, v) VALUES
  ('recording_enabled', '0'), ('recording_keep_days', '30'), ('recording_disk_warn_pct', '85'),
  ('signup_bonus', '0'), ('ticket_autoclose_days', '7'), ('lead_send_per_tick', '30'),
  ('telegram_alert_tickets', '0'), ('telegram_alert_customers', '0'), ('telegram_alert_events', '0')
ON DUPLICATE KEY UPDATE v=v;
