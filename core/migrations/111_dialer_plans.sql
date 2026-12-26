-- Any Call Switch: AI plans (dialer module). A monthly fee, an included-minute bundle,
-- a per-minute price after the bundle, and a cap on AI calls at once. One active
-- subscription per customer; the fee is taken from the wallet on assignment, then monthly.
CREATE TABLE ai_plans (
  id               INT AUTO_INCREMENT PRIMARY KEY,
  name             VARCHAR(80) NOT NULL,
  description      VARCHAR(255) NOT NULL DEFAULT '',
  monthly_fee      DECIMAL(16,6) NOT NULL DEFAULT 0,
  per_min_rate     DECIMAL(16,6) NOT NULL DEFAULT 0,
  included_minutes INT NOT NULL DEFAULT 0,
  max_concurrent   INT NOT NULL DEFAULT 0,
  self_service     TINYINT NOT NULL DEFAULT 1,
  status           ENUM('enabled','disabled') NOT NULL DEFAULT 'enabled',
  created_at       DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (name)
) ENGINE=InnoDB;

CREATE TABLE ai_subscriptions (
  id             INT AUTO_INCREMENT PRIMARY KEY,
  customer_id    INT NOT NULL,
  plan_id        INT NOT NULL,
  status         ENUM('active','suspended','cancelled') NOT NULL DEFAULT 'active',
  period_start   DATETIME NOT NULL,
  next_bill_at   DATETIME NOT NULL,
  minutes_used   INT NOT NULL DEFAULT 0,
  assigned_by    VARCHAR(80) NOT NULL DEFAULT '',
  note           VARCHAR(160) NOT NULL DEFAULT '',
  created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  cancelled_at   DATETIME NULL,
  KEY (customer_id, status),
  KEY (plan_id, status),
  KEY (status, next_bill_at)
) ENGINE=InnoDB;

CREATE TABLE ai_plan_charges (
  id              BIGINT AUTO_INCREMENT PRIMARY KEY,
  subscription_id INT NOT NULL,
  customer_id     INT NOT NULL,
  plan_id         INT NOT NULL,
  kind            ENUM('first','renewal') NOT NULL DEFAULT 'first',
  amount          DECIMAL(16,6) NOT NULL DEFAULT 0,
  balance_before  DECIMAL(16,6) NOT NULL DEFAULT 0,
  balance_after   DECIMAL(16,6) NOT NULL DEFAULT 0,
  created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (customer_id, created_at),
  KEY (created_at)
) ENGINE=InnoDB;

-- how each AI call was priced: plan bundle minutes used, the plan it ran on
ALTER TABLE ai_calls
  ADD COLUMN included_min INT NOT NULL DEFAULT 0 AFTER billed,
  ADD COLUMN rate         DECIMAL(16,6) NOT NULL DEFAULT 0 AFTER included_min,
  ADD COLUMN plan_id      INT NULL AFTER rate;
