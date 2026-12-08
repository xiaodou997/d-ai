-- from_version: 55
-- to_version: 56
-- created_at: 2026-12-08
-- description: cover pending and review settlements with the existing work index

BEGIN;
SELECT pg_advisory_xact_lock(82624001);
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM dai_schema_metadata WHERE singleton AND version=55) THEN
        RAISE EXCEPTION 'expected D-AI schema version 55';
    END IF;
END $$;

-- Applied in the schema release maintenance window. Aborting this transaction
-- restores the old partitioned index and all its children.
DROP INDEX bill_settlements_work;
CREATE INDEX bill_settlements_work ON bill_settlements(available_at,created_at) WHERE state IN ('pending','review');

UPDATE dai_schema_metadata SET version=56,updated_at=now() WHERE singleton AND version=55;
COMMIT;
