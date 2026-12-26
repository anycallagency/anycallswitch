-- Any Call Switch v0.4: money kinds used by the v0.4 modules (resellers, AI and campaigns, refills, bonuses, tickets).
ALTER TABLE ledger
  MODIFY kind ENUM('topup','adjust','refund','charge','voucher','payment','starting','number','sms','esim',
                   'reseller','ai','campaign','refill','bonus','subscription','kyc') NOT NULL;
