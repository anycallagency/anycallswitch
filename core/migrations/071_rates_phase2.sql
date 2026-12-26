-- Any Call Switch v0.4 rates, phase 2 (rates module, 07x range).
-- Effective dates on prefix and NPA-NXX rates. A rate whose start date is ahead is 'scheduled'; one whose end date
-- has passed is 'expired'. The call engine prices only 'active' rows; the rates job moves rows between the three
-- once a minute, so a dated rate starts and stops on its own. 'disabled' is a person's choice and dates never undo it.
ALTER TABLE rates
  MODIFY COLUMN status ENUM('active','disabled','scheduled','expired') NOT NULL DEFAULT 'active',
  ADD COLUMN effective_from DATE NULL AFTER status,
  ADD COLUMN effective_to DATE NULL AFTER effective_from,
  ADD KEY rt_eff (status, effective_from, effective_to);

ALTER TABLE npanxx_rates
  MODIFY COLUMN status ENUM('active','disabled','scheduled','expired') NOT NULL DEFAULT 'active',
  ADD COLUMN effective_from DATE NULL AFTER status,
  ADD COLUMN effective_to DATE NULL AFTER effective_from;

-- Jurisdiction data: the exchange type and the dates it is valid for, as the reference file gives them.
ALTER TABLE lerg
  ADD COLUMN kind VARCHAR(12) NOT NULL DEFAULT '' AFTER lata,
  ADD COLUMN eff_from DATE NULL AFTER kind,
  ADD COLUMN eff_to DATE NULL AFTER eff_from;

-- Caller-ID groups narrow a prefix rate: a caller-ID rate applies only when the caller's number starts with one of
-- the group's prefixes. It wins over the plain prefix rate of the same or a shorter prefix.
CREATE TABLE rate_cid_groups (
  id           INT AUTO_INCREMENT PRIMARY KEY,
  name         VARCHAR(80) NOT NULL UNIQUE,
  description  VARCHAR(255) NOT NULL DEFAULT '',
  status       ENUM('active','disabled') NOT NULL DEFAULT 'active',
  created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB;

CREATE TABLE rate_cid_members (
  id        INT AUTO_INCREMENT PRIMARY KEY,
  group_id  INT NOT NULL,
  prefix    VARCHAR(20) NOT NULL,
  note      VARCHAR(80) NOT NULL DEFAULT '',
  UNIQUE KEY (group_id, prefix),
  CONSTRAINT fk_rcid_member_group FOREIGN KEY (group_id) REFERENCES rate_cid_groups(id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE cid_rates (
  id           BIGINT AUTO_INCREMENT PRIMARY KEY,
  plan_id      INT NOT NULL,
  group_id     INT NOT NULL,
  prefix       VARCHAR(20) NOT NULL,
  description  VARCHAR(80) NOT NULL DEFAULT '',
  rate         DECIMAL(16,6) NOT NULL,
  connect_fee  DECIMAL(16,6) NOT NULL DEFAULT 0,
  increment    INT NOT NULL DEFAULT 60,
  min_seconds  INT NOT NULL DEFAULT 0,
  status       ENUM('active','disabled') NOT NULL DEFAULT 'active',
  created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (plan_id, group_id, prefix),
  KEY (plan_id, prefix),
  CONSTRAINT fk_cidrate_plan FOREIGN KEY (plan_id) REFERENCES rate_plans(id) ON DELETE CASCADE,
  CONSTRAINT fk_cidrate_group FOREIGN KEY (group_id) REFERENCES rate_cid_groups(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- Surcharge annexe versions. A version is a draft while it is edited, then published (immutable, and the one the
-- call path reads), then retired when a newer version is published. Existing rules become version 1, published.
CREATE TABLE surcharge_versions (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  annex_id      INT NOT NULL,
  version       INT NOT NULL,
  state         ENUM('draft','published','retired') NOT NULL DEFAULT 'draft',
  note          VARCHAR(255) NOT NULL DEFAULT '',
  created_by    VARCHAR(64) NOT NULL DEFAULT '',
  created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  published_at  DATETIME NULL,
  published_by  VARCHAR(64) NOT NULL DEFAULT '',
  UNIQUE KEY (annex_id, version),
  KEY (annex_id, state),
  CONSTRAINT fk_sver_annex FOREIGN KEY (annex_id) REFERENCES surcharge_annexes(id) ON DELETE CASCADE
) ENGINE=InnoDB;

INSERT INTO surcharge_versions (annex_id, version, state, note, published_at)
  SELECT id, 1, 'published', 'Rules before versions', NOW() FROM surcharge_annexes;

ALTER TABLE surcharges
  ADD COLUMN version_id INT NULL AFTER annex_id,
  ADD KEY (version_id, status),
  ADD CONSTRAINT fk_surcharge_version FOREIGN KEY (version_id) REFERENCES surcharge_versions(id) ON DELETE CASCADE;

UPDATE surcharges s JOIN surcharge_versions v ON v.annex_id=s.annex_id AND v.version=1 SET s.version_id=v.id;
