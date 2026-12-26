-- Staff accounts get a display name (the person behind the username).
ALTER TABLE admin_users ADD COLUMN name VARCHAR(80) NOT NULL DEFAULT '' AFTER username;
