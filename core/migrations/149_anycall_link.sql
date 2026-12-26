-- Any Call link: paste one Any Call API key and the switch sets up SMS and eSIM from Any Call by itself.
-- Rows the link manages carry source='anycall'; rows an admin typed (source='') are never touched by a sync.

-- SMS: what one part costs us per destination (Any Call prices differ by country), and who keeps the row.
ALTER TABLE sms_prices ADD COLUMN cost DECIMAL(16,6) NULL AFTER price,
  ADD COLUMN source VARCHAR(16) NOT NULL DEFAULT '' AFTER cost;

-- SMS: providers that cannot call us back can be asked for the status instead.
-- poll_url is a template with {id} (the provider's message id); poll_status_path reads the status from the reply,
-- which is then matched against dlr_delivered / dlr_failed like a delivery report.
ALTER TABLE sms_providers ADD COLUMN poll_url VARCHAR(500) NOT NULL DEFAULT '' AFTER in_id_field,
  ADD COLUMN poll_status_path VARCHAR(120) NOT NULL DEFAULT '' AFTER poll_url,
  ADD COLUMN source VARCHAR(16) NOT NULL DEFAULT '' AFTER poll_status_path;

-- eSIM: read the supplier's order status so a failed order is refunded at once, not after 6 hours.
ALTER TABLE esim_providers ADD COLUMN path_status VARCHAR(120) NOT NULL DEFAULT '' AFTER path_qr_url,
  ADD COLUMN status_failed VARCHAR(200) NOT NULL DEFAULT '' AFTER path_status,
  ADD COLUMN source VARCHAR(16) NOT NULL DEFAULT '' AFTER status_url;

ALTER TABLE esim_packages ADD COLUMN source VARCHAR(16) NOT NULL DEFAULT '' AFTER status,
  ADD COLUMN no_refund TINYINT(1) NOT NULL DEFAULT 0 AFTER source,
  ADD KEY esim_pkg_code (provider_id, provider_code);

INSERT IGNORE INTO settings (k, v) VALUES
  ('anycall_api_url', 'https://anycallagency.org/api/customer/v1'),
  ('anycall_api_key', ''),
  ('anycall_sms_markup', '30'),
  ('anycall_esim_markup', '30'),
  ('anycall_state', '');
