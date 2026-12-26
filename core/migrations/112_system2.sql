-- System module, round 2: the ticket form as in Any Call, announcement times and pictures, several SMTP
-- servers with failover, lead promo channels and progress, recording disk thresholds, role descriptions.
-- Numbered 112 so it never meets another module's next number (the runner sorts and skips gaps).

-- tickets: how the customer noticed the problem, one reported time per sample number, the customer's time zone
ALTER TABLE tickets
  ADD COLUMN detected_by ENUM('','CUSTOMER','MONITORING','TEST_CALL') NOT NULL DEFAULT '' AFTER scope,
  ADD COLUMN samples     TEXT        NULL AFTER numbers,
  ADD COLUMN timezone    VARCHAR(64) NOT NULL DEFAULT '' AFTER incident_at;

-- announcements: show and hide at a time of day (UTC), and an optional picture
ALTER TABLE announcements
  MODIFY starts_at DATETIME NULL,
  MODIFY ends_at   DATETIME NULL,
  ADD COLUMN image VARCHAR(80) NOT NULL DEFAULT '' AFTER link_label;
-- an end date used to mean "through that day"
UPDATE announcements SET ends_at = ends_at + INTERVAL 1 DAY - INTERVAL 1 SECOND WHERE ends_at IS NOT NULL;

-- SMTP servers, tried in order. The first enabled one is also written to the smtp_* settings for the rest of the switch.
CREATE TABLE smtp_servers (
  id           INT AUTO_INCREMENT PRIMARY KEY,
  label        VARCHAR(60)  NOT NULL,
  host         VARCHAR(253) NOT NULL,
  port         INT          NOT NULL DEFAULT 587,
  security     ENUM('none','starttls','tls') NOT NULL DEFAULT 'starttls',
  username     VARCHAR(160) NOT NULL DEFAULT '',
  password     VARCHAR(255) NOT NULL DEFAULT '',
  enabled      TINYINT(1)   NOT NULL DEFAULT 1,
  marketing    TINYINT(1)   NOT NULL DEFAULT 1,
  daily_limit  INT          NOT NULL DEFAULT 0,
  position     INT          NOT NULL DEFAULT 0,
  last_status  ENUM('','ok','failed') NOT NULL DEFAULT '',
  last_error   VARCHAR(255) NOT NULL DEFAULT '',
  last_at      DATETIME     NULL,
  created_at   DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (position)
) ENGINE=InnoDB;
INSERT INTO smtp_servers (label, host, port, security, username, password, position)
  SELECT 'Primary', h.v,
    COALESCE(CAST(NULLIF((SELECT v FROM settings WHERE k='smtp_port'), '') AS UNSIGNED), 587),
    COALESCE(NULLIF((SELECT v FROM settings WHERE k='smtp_security'), ''), 'starttls'),
    COALESCE((SELECT v FROM settings WHERE k='smtp_user'), ''),
    COALESCE((SELECT v FROM settings WHERE k='smtp_password'), ''), 1
  FROM settings h WHERE h.k='smtp_host' AND h.v<>'';

INSERT IGNORE INTO settings (k, v) VALUES ('mail_failover', '1'), ('lead_send_delay_ms', '0'), ('lead_paused', '0'),
  ('lead_signup_url', ''), ('recording_disk_crit_pct', '95');

-- lead promo: which send run a line belongs to, and the server it went through
ALTER TABLE lead_sends
  ADD COLUMN batch   VARCHAR(16) NOT NULL DEFAULT '',
  ADD COLUMN channel VARCHAR(60) NOT NULL DEFAULT '',
  ADD KEY (batch);

-- access control: a line saying what a role is for
ALTER TABLE staff_roles ADD COLUMN description VARCHAR(160) NOT NULL DEFAULT '';
