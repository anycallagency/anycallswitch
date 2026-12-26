-- Any Call Switch v0.4: security lists, security groups, caller-ID pools, screening policy, account security.

-- Groups. A group is what a plan or a customer attaches to; entries join a group from the list screen.
CREATE TABLE sec_groups (
  id           INT AUTO_INCREMENT PRIMARY KEY,
  kind         ENUM('callerid_block','callerid_allow','calling_block','npanxx_allow','npanxx_block') NOT NULL,
  group_name   VARCHAR(80) NOT NULL,
  description  VARCHAR(255) NOT NULL DEFAULT '',
  status       TINYINT NOT NULL DEFAULT 1,
  created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY (kind, group_name)
) ENGINE=InnoDB;

-- Named caller-ID pools a plan or customer may present from.
CREATE TABLE sec_pools (
  id           INT AUTO_INCREMENT PRIMARY KEY,
  pool_name    VARCHAR(80) NOT NULL UNIQUE,
  description  VARCHAR(255) NOT NULL DEFAULT '',
  status       TINYINT NOT NULL DEFAULT 1,
  created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB;

-- Every list entry. value is the caller ID, the destination prefix, the NPA-NXX or the pool number.
-- kind 'pool' rows are the Random Caller ID Pool: type and pool_id apply only to them.
CREATE TABLE sec_entries (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  kind          ENUM('callerid_block','callerid_allow','calling_block','npanxx_allow','npanxx_block','pool') NOT NULL,
  value         VARCHAR(32) NOT NULL,
  country_code  VARCHAR(4) NOT NULL DEFAULT '',
  description   VARCHAR(255) NOT NULL DEFAULT '',
  group_id      INT NULL,
  type          ENUM('toll_free','local') NULL,
  pool_id       INT NULL,
  status        TINYINT NOT NULL DEFAULT 1,
  created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (kind, value),
  KEY (kind, status),
  KEY (group_id),
  KEY (pool_id),
  CONSTRAINT fk_sec_entry_group FOREIGN KEY (group_id) REFERENCES sec_groups(id) ON DELETE SET NULL,
  CONSTRAINT fk_sec_entry_pool FOREIGN KEY (pool_id) REFERENCES sec_pools(id) ON DELETE SET NULL
) ENGINE=InnoDB;

-- Which plans and customers a group applies to. With no link, every active entry of the list applies.
CREATE TABLE sec_group_links (
  group_id   INT NOT NULL,
  target     ENUM('plan','customer') NOT NULL,
  target_id  INT NOT NULL,
  PRIMARY KEY (group_id, target, target_id),
  KEY (target, target_id),
  CONSTRAINT fk_sec_link_group FOREIGN KEY (group_id) REFERENCES sec_groups(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- Screening switches. One global row; plan and customer rows override it list by list.
-- NULL means "same as the level above". Actions: reject, random_tollfree, random_local, random_mixed.
CREATE TABLE sec_policy (
  scope                  ENUM('global','plan','customer') NOT NULL,
  scope_id               INT NOT NULL DEFAULT 0,
  callerid_block         TINYINT NULL,
  callerid_block_action  VARCHAR(20) NULL,
  callerid_allow         TINYINT NULL,
  callerid_allow_action  VARCHAR(20) NULL,
  calling_block          TINYINT NULL,
  calling_block_action   VARCHAR(20) NULL,
  npanxx_allow           TINYINT NULL,
  npanxx_allow_action    VARCHAR(20) NULL,
  npanxx_block           TINYINT NULL,
  npanxx_block_action    VARCHAR(20) NULL,
  pool_enabled           TINYINT NULL,
  pool_id                INT NULL,
  updated_at             DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (scope, scope_id),
  KEY (pool_id)
) ENGINE=InnoDB;

INSERT INTO sec_policy (scope, scope_id, callerid_block, callerid_block_action, callerid_allow, callerid_allow_action,
  calling_block, calling_block_action, npanxx_allow, npanxx_allow_action, npanxx_block, npanxx_block_action, pool_enabled)
VALUES ('global', 0, 0, 'reject', 0, 'reject', 0, 'reject', 0, 'reject', 0, 'reject', 0);

-- Sign-in events for staff and customers (Activity Log).
CREATE TABLE sec_login_events (
  id              BIGINT AUTO_INCREMENT PRIMARY KEY,
  created_at      DATETIME NOT NULL,
  actor_type      ENUM('admin','customer','reseller','app') NOT NULL,
  user_id         INT NULL,
  username        VARCHAR(160) NOT NULL DEFAULT '',
  event_type      VARCHAR(32) NOT NULL,
  event_category  VARCHAR(16) NOT NULL DEFAULT 'auth',
  success         TINYINT NOT NULL DEFAULT 1,
  ip_address      VARCHAR(64) NOT NULL DEFAULT '',
  user_agent      VARCHAR(255) NOT NULL DEFAULT '',
  browser         VARCHAR(40) NOT NULL DEFAULT '',
  os              VARCHAR(40) NOT NULL DEFAULT '',
  device_type     VARCHAR(16) NOT NULL DEFAULT '',
  device_id       CHAR(32) NOT NULL DEFAULT '',
  route           VARCHAR(120) NOT NULL DEFAULT '',
  actor_user_id   INT NULL,
  actor_username  VARCHAR(64) NOT NULL DEFAULT '',
  detail          VARCHAR(255) NOT NULL DEFAULT '',
  KEY (created_at),
  KEY (actor_type, user_id, created_at),
  KEY (ip_address),
  KEY (event_type, created_at)
) ENGINE=InnoDB;

-- One row per signed-in session (Login Devices). token_hash links to sessions / portal_sessions.
CREATE TABLE sec_sessions (
  id                   BIGINT AUTO_INCREMENT PRIMARY KEY,
  actor_type           ENUM('admin','customer','reseller','app') NOT NULL,
  user_id              INT NOT NULL,
  username             VARCHAR(160) NOT NULL DEFAULT '',
  token_hash           CHAR(64) NULL,
  device_id            CHAR(32) NOT NULL DEFAULT '',
  browser              VARCHAR(40) NOT NULL DEFAULT '',
  os                   VARCHAR(40) NOT NULL DEFAULT '',
  device_type          VARCHAR(16) NOT NULL DEFAULT '',
  user_agent           VARCHAR(255) NOT NULL DEFAULT '',
  ip_address           VARCHAR(64) NOT NULL DEFAULT '',
  created_at           DATETIME NOT NULL,
  last_seen_at         DATETIME NOT NULL,
  expires_at           DATETIME NULL,
  revoked_at           DATETIME NULL,
  revoked_by_username  VARCHAR(64) NOT NULL DEFAULT '',
  revoked_reason       VARCHAR(120) NOT NULL DEFAULT '',
  UNIQUE KEY (token_hash),
  KEY (actor_type, user_id),
  KEY (created_at)
) ENGINE=InnoDB;
