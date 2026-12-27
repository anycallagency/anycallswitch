-- Any Call Switch: money held for AI minutes. The provider reports a call minutes after it ended;
-- until its charge is posted the money stays held here, also across restarts.
CREATE TABLE IF NOT EXISTS ai_holds (
  id               BIGINT AUTO_INCREMENT PRIMARY KEY,
  campaign_call_id BIGINT NOT NULL,
  customer_id      INT NOT NULL,
  agent_id         INT NOT NULL,
  minutes          INT NOT NULL,
  included         INT NOT NULL DEFAULT 0,
  rate             DECIMAL(16,6) NOT NULL DEFAULT 0,
  amount           DECIMAL(16,6) NOT NULL DEFAULT 0,
  max_secs         INT NOT NULL,
  started_at       DATETIME NOT NULL,
  ended_at         DATETIME NULL,
  secs             INT NOT NULL DEFAULT 0,
  ai_call_id       BIGINT NULL,
  released_at      DATETIME NULL,
  KEY (released_at, customer_id),
  KEY (agent_id, started_at),
  KEY (campaign_call_id)
) ENGINE=InnoDB;
