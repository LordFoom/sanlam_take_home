-- 0002_account_role.sql — add a role to accounts for access control.
--
-- The DB is the source of truth for who is a member vs an admin; the signed
-- token is a snapshot of this, read at mint time. Authorization rules live in
-- code (internal/auth); this column makes "who is an admin" auditable with a
-- plain query. Valid values are defined by the auth package and enforced here by
-- the CHECK constraint.

ALTER TABLE accounts ADD COLUMN role TEXT NOT NULL DEFAULT 'member'
    CHECK (role IN ('member', 'admin'));
