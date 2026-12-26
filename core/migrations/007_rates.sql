-- 007: rates module. Providers, jurisdiction (LERG / NPA-NXX) pricing,
-- surcharges and background imports with history and rejected rows.

-- ---------------------------------------------------------------- providers
-- A provider is the company we buy minutes from. It owns one or more trunks (carriers).
CREATE TABLE providers (
  id                  INT AUTO_INCREMENT PRIMARY KEY,
  name                VARCHAR(80)  NOT NULL UNIQUE,
  currency            CHAR(3)      NOT NULL DEFAULT 'USD',
  balance             DECIMAL(16,6) NOT NULL DEFAULT 0,
  balance_updated_at  DATETIME NULL,
  account_ref         VARCHAR(80)  NOT NULL DEFAULT '',
  noc_email           VARCHAR(160) NOT NULL DEFAULT '',
  noc_phone           VARCHAR(40)  NOT NULL DEFAULT '',
  notes               VARCHAR(500) NOT NULL DEFAULT '',
  status              ENUM('active','disabled') NOT NULL DEFAULT 'active',
  created_at          DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB;

ALTER TABLE carriers
  ADD COLUMN provider_id INT NULL AFTER company,
  ADD CONSTRAINT fk_carrier_provider FOREIGN KEY (provider_id) REFERENCES providers(id) ON DELETE SET NULL;

-- Refill log: money paid to (credit) or corrected with (adjust) a provider. Accounting only.
CREATE TABLE provider_refills (
  id             BIGINT AUTO_INCREMENT PRIMARY KEY,
  provider_id    INT NOT NULL,
  kind           ENUM('credit','adjust') NOT NULL,
  amount         DECIMAL(16,6) NOT NULL,
  balance_after  DECIMAL(16,6) NOT NULL,
  reference      VARCHAR(80)  NOT NULL,
  reason         VARCHAR(255) NOT NULL DEFAULT '',
  note           VARCHAR(255) NOT NULL DEFAULT '',
  created_by     VARCHAR(64)  NOT NULL DEFAULT '',
  created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (provider_id, created_at),
  CONSTRAINT fk_prefill_provider FOREIGN KEY (provider_id) REFERENCES providers(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- jurisdiction
-- Prefix rates may carry US jurisdiction prices. 0 means "not set: use the base rate".
ALTER TABLE rates
  ADD COLUMN rate_inter DECIMAL(16,6) NOT NULL DEFAULT 0 AFTER rate,
  ADD COLUMN rate_intra DECIMAL(16,6) NOT NULL DEFAULT 0 AFTER rate_inter,
  ADD COLUMN rate_indet DECIMAL(16,6) NOT NULL DEFAULT 0 AFTER rate_intra;

-- NPA-NXX rates have no prefix: they match the called number's NPA-NXX (NANP only)
-- and price it by jurisdiction. They win over the plan's prefix rate for that NPA-NXX.
CREATE TABLE npanxx_rates (
  id            BIGINT AUTO_INCREMENT PRIMARY KEY,
  plan_id       INT NOT NULL,
  npa           CHAR(3) NOT NULL,
  nxx           CHAR(3) NOT NULL,
  description   VARCHAR(80) NOT NULL DEFAULT '',
  rate_inter    DECIMAL(16,6) NOT NULL,
  rate_intra    DECIMAL(16,6) NOT NULL DEFAULT 0,
  rate_indet    DECIMAL(16,6) NOT NULL DEFAULT 0,
  connect_fee   DECIMAL(16,6) NOT NULL DEFAULT 0,
  increment     INT NOT NULL DEFAULT 60,
  min_seconds   INT NOT NULL DEFAULT 0,
  status        ENUM('active','disabled') NOT NULL DEFAULT 'active',
  UNIQUE KEY (plan_id, npa, nxx),
  CONSTRAINT fk_npanxx_plan FOREIGN KEY (plan_id) REFERENCES rate_plans(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- LERG-style exchange data: where an NPA-NXX is. Looked up by the (npa, nxx) key.
-- country is a rating input: a NULL or cross-country pair never resolves as interstate.
CREATE TABLE lerg (
  npa          CHAR(3) NOT NULL,
  nxx          CHAR(3) NOT NULL,
  state        CHAR(2) NOT NULL,
  country      CHAR(2) NULL,
  ocn          VARCHAR(8)  NOT NULL DEFAULT '',
  company      VARCHAR(80) NOT NULL DEFAULT '',
  rate_center  VARCHAR(40) NOT NULL DEFAULT '',
  lata         VARCHAR(5)  NOT NULL DEFAULT '',
  job_id       BIGINT NULL,
  PRIMARY KEY (npa, nxx),
  KEY (state),
  KEY (job_id)
) ENGINE=InnoDB;

-- ---------------------------------------------------------------- surcharges
-- An annexe is a named set of surcharge rules. A plan points at one annexe.
CREATE TABLE surcharge_annexes (
  id           INT AUTO_INCREMENT PRIMARY KEY,
  name         VARCHAR(80) NOT NULL UNIQUE,
  provider_id  INT NULL,
  currency     CHAR(3) NOT NULL DEFAULT 'USD',
  notes        VARCHAR(255) NOT NULL DEFAULT '',
  status       ENUM('active','disabled') NOT NULL DEFAULT 'active',
  created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  CONSTRAINT fk_annex_provider FOREIGN KEY (provider_id) REFERENCES providers(id) ON DELETE SET NULL
) ENGINE=InnoDB;

CREATE TABLE surcharges (
  id              BIGINT AUTO_INCREMENT PRIMARY KEY,
  annex_id        INT NOT NULL,
  name            VARCHAR(80) NOT NULL,
  kind            ENUM('per_minute','percent','per_call') NOT NULL DEFAULT 'per_minute',
  mode            ENUM('additive','override') NOT NULL DEFAULT 'additive',
  amount          DECIMAL(16,6) NOT NULL,
  priority        INT NOT NULL DEFAULT 0,
  origin_cc       VARCHAR(6)  NOT NULL DEFAULT '',
  dest_cc         VARCHAR(6)  NOT NULL DEFAULT '',
  dest_prefix     VARCHAR(20) NOT NULL DEFAULT '',
  npa             VARCHAR(3)  NOT NULL DEFAULT '',
  nxx             VARCHAR(3)  NOT NULL DEFAULT '',
  jurisdiction    ENUM('any','inter','intra','indeterminate') NOT NULL DEFAULT 'any',
  billing_type    ENUM('any','prefix','npanxx') NOT NULL DEFAULT 'any',
  effective_from  DATE NULL,
  effective_to    DATE NULL,
  status          ENUM('active','disabled') NOT NULL DEFAULT 'active',
  created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (annex_id, status),
  CONSTRAINT fk_surcharge_annex FOREIGN KEY (annex_id) REFERENCES surcharge_annexes(id) ON DELETE CASCADE
) ENGINE=InnoDB;

ALTER TABLE rate_plans
  ADD COLUMN surcharge_annex_id INT NULL,
  ADD CONSTRAINT fk_plan_annex FOREIGN KEY (surcharge_annex_id) REFERENCES surcharge_annexes(id) ON DELETE SET NULL;

-- ---------------------------------------------------------------- imports
-- Every import is a background job. The file is stored in chunks, processed a chunk
-- at a time, and every change it makes is recorded so the import can be reversed.
CREATE TABLE import_jobs (
  id              BIGINT AUTO_INCREMENT PRIMARY KEY,
  kind            ENUM('rates','npanxx','provider_rates','surcharges','lerg') NOT NULL,
  file_name       VARCHAR(160) NOT NULL DEFAULT '',
  status          ENUM('queued','running','done','failed','cancelled','reverted') NOT NULL DEFAULT 'queued',
  mode            ENUM('merge','replace') NOT NULL DEFAULT 'merge',
  plan_id         INT NULL,
  carrier_id      INT NULL,
  annex_id        INT NULL,
  dataset         VARCHAR(80) NOT NULL DEFAULT '',
  options         TEXT NOT NULL,
  total_rows      INT NOT NULL DEFAULT 0,
  processed_rows  INT NOT NULL DEFAULT 0,
  written         INT NOT NULL DEFAULT 0,
  unchanged       INT NOT NULL DEFAULT 0,
  removed         INT NOT NULL DEFAULT 0,
  rejected        INT NOT NULL DEFAULT 0,
  chunks_total    INT NOT NULL DEFAULT 0,
  chunk_next      INT NOT NULL DEFAULT 0,
  error           VARCHAR(255) NOT NULL DEFAULT '',
  created_by      VARCHAR(64) NOT NULL DEFAULT '',
  created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  started_at      DATETIME NULL,
  finished_at     DATETIME NULL,
  lease_until     DATETIME NULL,
  reverted_at     DATETIME NULL,
  reverted_by     VARCHAR(64) NOT NULL DEFAULT '',
  KEY (status),
  KEY (kind, created_at)
) ENGINE=InnoDB;

CREATE TABLE import_chunks (
  job_id  BIGINT NOT NULL,
  seq     INT NOT NULL,
  data    MEDIUMBLOB NOT NULL,
  PRIMARY KEY (job_id, seq),
  CONSTRAINT fk_ichunk_job FOREIGN KEY (job_id) REFERENCES import_jobs(id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE import_rejects (
  id      BIGINT AUTO_INCREMENT PRIMARY KEY,
  job_id  BIGINT NOT NULL,
  line    INT NOT NULL,
  code    VARCHAR(40) NOT NULL,
  field   VARCHAR(40) NOT NULL DEFAULT '',
  reason  VARCHAR(255) NOT NULL,
  raw     VARCHAR(1000) NOT NULL DEFAULT '',
  KEY (job_id, line),
  KEY (code),
  CONSTRAINT fk_ireject_job FOREIGN KEY (job_id) REFERENCES import_jobs(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- prev NULL: the job inserted the row (reverse deletes it); otherwise the row as it was.
CREATE TABLE import_changes (
  id      BIGINT AUTO_INCREMENT PRIMARY KEY,
  job_id  BIGINT NOT NULL,
  rkey    VARCHAR(255) NOT NULL,
  prev    MEDIUMTEXT NULL,
  KEY (job_id, id),
  CONSTRAINT fk_ichange_job FOREIGN KEY (job_id) REFERENCES import_jobs(id) ON DELETE CASCADE
) ENGINE=InnoDB;
