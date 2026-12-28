-- from_version: 56
-- to_version: 57
-- created_at: 2026-12-28
-- description: index refunded settlements by actual return time across request partitions

BEGIN;
SELECT pg_advisory_xact_lock(82624001);
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM dai_schema_metadata WHERE singleton AND version=56) THEN
        RAISE EXCEPTION 'expected D-AI schema version 56';
    END IF;
END $$;

-- Run during the maintenance window. PostgreSQL builds child indexes on
-- existing request partitions and creates them on future partitions.
CREATE INDEX bill_settlements_refunds ON bill_settlements(refunded_at DESC,request_id DESC) WHERE state='refunded';

UPDATE dai_schema_metadata SET version=57,updated_at=now() WHERE singleton AND version=56;
COMMIT;
