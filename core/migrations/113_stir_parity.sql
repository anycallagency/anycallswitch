-- stir module, UI parity round: abuse statuses and fields, evidence, key replacement time,
-- deletion request source, trusted addresses for the Security Center.

ALTER TABLE stir_keys ADD COLUMN replaced_at DATETIME NULL AFTER status;

ALTER TABLE abuse_reports MODIFY status ENUM('new','investigating','resolved','rejected','actioned','not_ours','closed') NOT NULL DEFAULT 'new';
UPDATE abuse_reports SET status='actioned' WHERE status='resolved';
UPDATE abuse_reports SET status='closed' WHERE status='rejected';
ALTER TABLE abuse_reports MODIFY status ENUM('new','investigating','actioned','not_ours','closed') NOT NULL DEFAULT 'new';
ALTER TABLE abuse_reports
  ADD COLUMN reported_account VARCHAR(120) NOT NULL DEFAULT '' AFTER called_number,
  ADD COLUMN reporter_contact VARCHAR(120) NOT NULL DEFAULT '' AFTER email,
  ADD COLUMN evidence_name VARCHAR(160) NOT NULL DEFAULT '',
  ADD COLUMN evidence_type VARCHAR(80)  NOT NULL DEFAULT '',
  ADD COLUMN evidence_size INT NOT NULL DEFAULT 0,
  ADD COLUMN evidence MEDIUMBLOB NULL;

ALTER TABLE deletion_requests
  ADD COLUMN source VARCHAR(20) NOT NULL DEFAULT 'portal' AFTER reason,
  ADD COLUMN source_detail VARCHAR(160) NOT NULL DEFAULT '' AFTER source;

CREATE TABLE sc_trusted (
  id          INT AUTO_INCREMENT PRIMARY KEY,
  kind        ENUM('ip','range','carrier') NOT NULL DEFAULT 'ip',
  address     VARCHAR(64)  NOT NULL,
  description VARCHAR(160) NOT NULL DEFAULT '',
  created_by  VARCHAR(60)  NOT NULL DEFAULT '',
  created_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (address)
) ENGINE=InnoDB;

-- Failed Calls looks up "Signed" by the call uniqueid
ALTER TABLE stir_sign_log ADD KEY sign_uniqueid (uniqueid);
