-- Idempotency-Key for refills through the API (27 Dec 2026): the key, what was asked and the first answer,
-- written in the same transaction as the money. A repeat gets the first answer and moves no money.
CREATE TABLE IF NOT EXISTS api_idempotency (
  idem_key    VARCHAR(200) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
  fingerprint CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  response    TEXT NOT NULL,
  created_by  VARCHAR(64) NOT NULL DEFAULT '',
  created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB;
