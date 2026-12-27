-- STIR/SHAKEN rules of one plan: the lowest level that is signed, calls that need level A or B,
-- and checking the signature of incoming calls. Every default keeps what the switch did before.
-- IF NOT EXISTS: an update that stopped in the middle runs all of this again.
ALTER TABLE rate_plans
  ADD COLUMN IF NOT EXISTS stir_min           ENUM('A','B','C')               NOT NULL DEFAULT 'C'    AFTER stir_max,
  ADD COLUMN IF NOT EXISTS stir_require_ab    TINYINT(1)                      NOT NULL DEFAULT 0      AFTER stir_min,
  ADD COLUMN IF NOT EXISTS stir_verify        TINYINT(1)                      NOT NULL DEFAULT 0      AFTER stir_require_ab,
  ADD COLUMN IF NOT EXISTS stir_verify_action ENUM('none','sip403','sip503')  NOT NULL DEFAULT 'none' AFTER stir_verify;

-- certificate authorities whose signers are believed when an incoming call is checked
CREATE TABLE IF NOT EXISTS stir_cas (
  id          INT AUTO_INCREMENT PRIMARY KEY,
  name        VARCHAR(120) NOT NULL DEFAULT '',
  subject     VARCHAR(255) NOT NULL DEFAULT '',
  fingerprint CHAR(64)     NOT NULL,
  not_after   DATETIME     NOT NULL,
  pem         TEXT         NOT NULL,
  created_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  created_by  VARCHAR(60)  NOT NULL DEFAULT '',
  UNIQUE KEY (fingerprint)
) ENGINE=InnoDB;

-- incoming calls are written here too: which call, whose number, and two more results
-- (none = the call had no signature, unchecked = the signature could not be judged)
ALTER TABLE stir_verifications
  MODIFY COLUMN result ENUM('pass','fail','none','unchecked') NOT NULL,
  ADD COLUMN IF NOT EXISTS uniqueid    VARCHAR(64) NOT NULL DEFAULT '' AFTER source,
  ADD COLUMN IF NOT EXISTS customer_id INT NULL AFTER uniqueid,
  ADD COLUMN IF NOT EXISTS carrier_id  INT NULL AFTER customer_id,
  ADD COLUMN IF NOT EXISTS refused     TINYINT(1)  NOT NULL DEFAULT 0 AFTER result,
  ADD KEY IF NOT EXISTS verify_uniqueid (uniqueid),
  -- the newest of one source or result; the counts of the last 24 hours, answered from the index alone
  ADD KEY IF NOT EXISTS verify_source (source, id),
  ADD KEY IF NOT EXISTS verify_result (result, id),
  ADD KEY IF NOT EXISTS verify_day (source, at, customer_id, result, refused);
