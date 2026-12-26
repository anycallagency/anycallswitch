-- Any Call numbers through the linked API key: a number on sale at Any Call is kept with its Any Call id,
-- so a customer's purchase on the switch buys that exact number at Any Call first.
ALTER TABLE dids ADD COLUMN IF NOT EXISTS anycall_id INT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uq_dids_anycall ON dids (anycall_id);
ALTER TABLE number_providers ADD COLUMN IF NOT EXISTS source VARCHAR(20) NOT NULL DEFAULT ''
;
-- 1 once the switch has bought the number at Any Call: a customer releasing it here does not give it back
-- to Any Call, so it returns to this switch's own stock and is not bought twice
ALTER TABLE dids ADD COLUMN IF NOT EXISTS anycall_owned TINYINT(1) NOT NULL DEFAULT 0
