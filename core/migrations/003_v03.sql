-- Any Call Switch v0.3: money kinds used by inbound numbers (004), SMS and eSIM (005).
ALTER TABLE ledger
  MODIFY kind ENUM('topup','adjust','refund','charge','voucher','payment','starting','number','sms','esim') NOT NULL;
