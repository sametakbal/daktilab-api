-- Additional indexes for token/code expiry cleanup queries.
create index if not exists auth_codes_expires_idx on auth_codes (expires_at);
create index if not exists refresh_tokens_user_expires_idx on refresh_tokens (user_id, expires_at);
