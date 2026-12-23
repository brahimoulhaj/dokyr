-- The Laravel app's "remember me" login, and its logout from every device, keep a token here.
ALTER TABLE users ADD COLUMN remember_token TEXT;
