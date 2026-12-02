-- security-hardening: record which user (if any) started an OIDC flow, so
-- only that user may have the resulting identity attached to their account.
-- A session that appears only on the callback request never authorizes a
-- link (login CSRF). NULL means an anonymous start.
ALTER TABLE oidc_login_state
    ADD COLUMN link_user_id uuid NULL REFERENCES users(id) ON DELETE CASCADE;
