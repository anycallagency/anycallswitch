-- Any Call Switch: calls in progress, so a restart or crash loses neither a call record nor its charge.
-- One row per call, written before it is dialled and deleted in the transaction that writes its
-- call record. Empty when nobody is talking.
CREATE TABLE IF NOT EXISTS open_calls (
  uniqueid     VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL PRIMARY KEY,
  customer_id  INT NULL,
  channel      VARCHAR(120) NOT NULL DEFAULT '',
  hold         DECIMAL(16,6) NOT NULL DEFAULT 0,
  started_at   DATETIME(3) NOT NULL,
  answered_at  DATETIME(3) NULL,
  seen_at      DATETIME(3) NULL,
  data         MEDIUMTEXT NOT NULL
) ENGINE=InnoDB;
