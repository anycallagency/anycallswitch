-- Deleting a customer keeps the money history (27 Dec 2026). The customer's name, account manager and reseller
-- move to deleted_customers, and the tables that record money, sales or who asked for a deletion no longer
-- lose their rows (CASCADE) or the customer's id (SET NULL) with the customer. Their indexes stay.
-- Dropping a foreign key only changes the table definition: no rows are copied.
CREATE TABLE IF NOT EXISTS deleted_customers (
  id                 INT PRIMARY KEY,          -- the customer's old id, never given to anyone else
  name               VARCHAR(120) NOT NULL,    -- "Customer #12" when the personal data had to be erased
  company            VARCHAR(160) NOT NULL DEFAULT '',
  account_manager_id INT NULL,
  reseller_id        INT NULL,
  deleted_by         VARCHAR(64) NOT NULL DEFAULT '',
  deleted_at         DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY (account_manager_id),
  KEY (reseller_id)
) ENGINE=InnoDB;

ALTER TABLE ledger DROP FOREIGN KEY IF EXISTS fk_ledger_cust;
ALTER TABLE payments DROP FOREIGN KEY IF EXISTS fk_pay_cust;
ALTER TABLE vouchers DROP FOREIGN KEY IF EXISTS fk_vou_cust;
ALTER TABLE esim_orders DROP FOREIGN KEY IF EXISTS fk_eso_cust;
ALTER TABLE sms_messages DROP FOREIGN KEY IF EXISTS fk_smsm_cust;
ALTER TABLE did_orders DROP FOREIGN KEY IF EXISTS fk_dord_cust;
ALTER TABLE promo_redemptions DROP FOREIGN KEY IF EXISTS fk_promo_red_cust;
ALTER TABLE signup_bonus_paid DROP FOREIGN KEY IF EXISTS fk_sbonus_cust;
ALTER TABLE reseller_ledger DROP FOREIGN KEY IF EXISTS fk_rled_cust;
ALTER TABLE deletion_requests DROP FOREIGN KEY IF EXISTS fk_delreq_cust;
