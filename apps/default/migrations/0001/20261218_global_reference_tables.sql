-- Profile types, relationship types and countries are global reference data
-- (seeded with no tenant). Their models now opt out of tenancy enrollment;
-- this removes the row-level policy enrollment installed earlier, so every
-- caller reads them, not only callers allowed to read across tenants.
-- Idempotent. Runs in the migration's transaction: lock_timeout keeps it from
-- queueing behind live reads of these tables.
SET LOCAL lock_timeout = '5s';

ALTER TABLE IF EXISTS profile_types NO FORCE ROW LEVEL SECURITY;
ALTER TABLE IF EXISTS profile_types DISABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS app_tenancy_isolation ON profile_types;
DROP POLICY IF EXISTS app_tenancy_isolation_next ON profile_types;

ALTER TABLE IF EXISTS relationship_types NO FORCE ROW LEVEL SECURITY;
ALTER TABLE IF EXISTS relationship_types DISABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS app_tenancy_isolation ON relationship_types;
DROP POLICY IF EXISTS app_tenancy_isolation_next ON relationship_types;

ALTER TABLE IF EXISTS countries NO FORCE ROW LEVEL SECURITY;
ALTER TABLE IF EXISTS countries DISABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS app_tenancy_isolation ON countries;
DROP POLICY IF EXISTS app_tenancy_isolation_next ON countries;
