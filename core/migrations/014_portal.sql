-- Any Call Switch v0.4: customer portal (devices, plan catalogue, plan change requests).

-- which browser a portal session came from, and when it was last used (Security page)
ALTER TABLE portal_sessions
  ADD COLUMN user_agent VARCHAR(200) NOT NULL DEFAULT '' AFTER ip,
  ADD COLUMN last_seen DATETIME NULL AFTER created_at;

-- plans every customer may see in My Plan and move to from Change Plan
CREATE TABLE portal_plans (
  plan_id  INT PRIMARY KEY,
  sort     INT NOT NULL DEFAULT 0,
  note     VARCHAR(200) NOT NULL DEFAULT '',
  CONSTRAINT fk_pplan_plan FOREIGN KEY (plan_id) REFERENCES rate_plans(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- extra plans opened to one customer only
CREATE TABLE portal_plan_grants (
  customer_id  INT NOT NULL,
  plan_id      INT NOT NULL,
  PRIMARY KEY (customer_id, plan_id),
  CONSTRAINT fk_pgrant_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE,
  CONSTRAINT fk_pgrant_plan FOREIGN KEY (plan_id) REFERENCES rate_plans(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- a customer asking to move to another plan; staff approve or decline
CREATE TABLE portal_plan_requests (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  customer_id   INT NOT NULL,
  from_plan_id  INT NULL,
  to_plan_id    INT NOT NULL,
  note          VARCHAR(255) NOT NULL DEFAULT '',
  status        ENUM('pending','approved','declined','cancelled','applied') NOT NULL DEFAULT 'pending',
  answer        VARCHAR(255) NOT NULL DEFAULT '',
  decided_by    VARCHAR(64) NOT NULL DEFAULT '',
  created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  decided_at    DATETIME NULL,
  KEY (status, created_at),
  KEY (customer_id, created_at),
  CONSTRAINT fk_preq_cust FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE,
  CONSTRAINT fk_preq_from FOREIGN KEY (from_plan_id) REFERENCES rate_plans(id) ON DELETE SET NULL,
  CONSTRAINT fk_preq_to FOREIGN KEY (to_plan_id) REFERENCES rate_plans(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- off: no plan changes from the portal; request: staff approve each one; self: the customer switches at once
INSERT IGNORE INTO settings (k, v) VALUES ('portal_plan_change', 'request'), ('portal_profile_edit', '1');
