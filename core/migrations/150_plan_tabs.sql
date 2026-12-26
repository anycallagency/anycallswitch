-- Plan page tabs: caller-ID and dialled-prefix routing, jurisdiction (state) blocking,
-- STIR/SHAKEN per plan.

-- Routing rules per plan. A caller-ID rule is checked first, then a dialled-prefix rule,
-- then the price's own route group, then the plan's route group. Longest prefix wins.
CREATE TABLE IF NOT EXISTS plan_routes (
  id             INT AUTO_INCREMENT PRIMARY KEY,
  plan_id        INT NOT NULL,
  match_on       ENUM('callerid','dialled') NOT NULL,
  prefix         VARCHAR(20) NOT NULL,
  route_group_id INT NOT NULL,
  description    VARCHAR(120) NOT NULL DEFAULT '',
  status         ENUM('active','disabled') NOT NULL DEFAULT 'active',
  created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY plan_route (plan_id, match_on, prefix),
  CONSTRAINT fk_plan_route_plan FOREIGN KEY (plan_id) REFERENCES rate_plans (id) ON DELETE CASCADE,
  CONSTRAINT fk_plan_route_group FOREIGN KEY (route_group_id) REFERENCES route_groups (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Jurisdiction blocking for North American (+1) numbers, by the state or province the
-- LERG gives for the called NPA-NXX.
ALTER TABLE rate_plans
  ADD COLUMN geo_enabled TINYINT(1) NOT NULL DEFAULT 0,
  ADD COLUMN geo_default ENUM('allow','block') NOT NULL DEFAULT 'allow',
  ADD COLUMN geo_unknown ENUM('allow','block') NOT NULL DEFAULT 'allow',
  ADD COLUMN stir_mode   ENUM('switch','off') NOT NULL DEFAULT 'switch',
  ADD COLUMN stir_max    ENUM('none','A','B','C') NOT NULL DEFAULT 'none';

CREATE TABLE IF NOT EXISTS plan_geo_rules (
  id         INT AUTO_INCREMENT PRIMARY KEY,
  plan_id    INT NOT NULL,
  state      VARCHAR(4) NOT NULL,
  action     ENUM('allow','block') NOT NULL,
  note       VARCHAR(120) NOT NULL DEFAULT '',
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY plan_geo (plan_id, state),
  CONSTRAINT fk_plan_geo_plan FOREIGN KEY (plan_id) REFERENCES rate_plans (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
