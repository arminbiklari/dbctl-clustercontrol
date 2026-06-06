-- request_id stores the chi request id (e.g. "hostname/base32-counter"), which
-- routinely exceeds 36 chars. Widen so audit INSERTs don't fail with 22001.
ALTER TABLE audit_log ALTER COLUMN request_id TYPE TEXT;
