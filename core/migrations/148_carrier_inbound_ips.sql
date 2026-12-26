-- A carrier often sends calls from more addresses than the one its host name points to
-- (several media/signalling nodes behind one SIP name). inbound_ips lists those extra
-- addresses or networks, comma separated; they are matched to the trunk next to its host.
ALTER TABLE carriers ADD COLUMN inbound_ips VARCHAR(500) NOT NULL DEFAULT '' AFTER transport;
