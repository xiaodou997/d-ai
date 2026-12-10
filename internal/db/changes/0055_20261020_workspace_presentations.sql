-- from_version: 54
-- to_version: 55
-- created_at: 2026-10-20
-- description: private editable presentation projects and revision history
BEGIN;
SELECT pg_advisory_xact_lock(82624001);
DO $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM dai_schema_metadata WHERE singleton AND version=54) THEN RAISE EXCEPTION 'expected D-AI schema version 54'; END IF;
END $$;
-- Workspace presentations.
CREATE TABLE ai_workspace_presentations (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
 tenant_id TEXT NOT NULL REFERENCES iam_tenants(tenant_id) ON DELETE CASCADE,
 user_id TEXT NOT NULL, user_type INTEGER NOT NULL DEFAULT 4 CHECK(user_type=4),
 title TEXT NOT NULL CHECK(length(btrim(title)) BETWEEN 1 AND 120),
 revision BIGINT NOT NULL DEFAULT 1 CHECK(revision>0),
 pages INTEGER NOT NULL CHECK(pages BETWEEN 1 AND 30),style_id TEXT NOT NULL DEFAULT '',
 document TEXT NOT NULL CHECK(octet_length(document)<=8388608 AND jsonb_typeof(document::jsonb)='object'),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 FOREIGN KEY(user_id,tenant_id,user_type) REFERENCES iam_accounts(user_id,tenant_id,user_type) ON DELETE CASCADE,
 UNIQUE(id,tenant_id,user_id)
);
CREATE INDEX ai_workspace_presentations_owner ON ai_workspace_presentations(tenant_id,user_id,created_at DESC,id DESC);
CREATE TABLE ai_workspace_presentation_versions (
 presentation_id UUID NOT NULL,tenant_id TEXT NOT NULL,user_id TEXT NOT NULL,
 revision BIGINT NOT NULL CHECK(revision>0),title TEXT NOT NULL,pages INTEGER NOT NULL,style_id TEXT NOT NULL,
 document TEXT NOT NULL CHECK(octet_length(document)<=8388608),created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 PRIMARY KEY(presentation_id,revision),
 FOREIGN KEY(presentation_id,tenant_id,user_id) REFERENCES ai_workspace_presentations(id,tenant_id,user_id) ON DELETE CASCADE
);
CREATE TABLE ai_workspace_presentation_mutations (
 scope TEXT NOT NULL,key TEXT NOT NULL,fingerprint TEXT NOT NULL,
 presentation_id UUID NOT NULL,tenant_id TEXT NOT NULL,user_id TEXT NOT NULL,result JSONB NOT NULL,
 PRIMARY KEY(scope,key),
 FOREIGN KEY(presentation_id,tenant_id,user_id) REFERENCES ai_workspace_presentations(id,tenant_id,user_id) ON DELETE CASCADE
);
CREATE FUNCTION ai_workspace_deleted_user_presentations() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.status='deleted' AND OLD.status IS DISTINCT FROM NEW.status AND NEW.user_type=4 THEN
 DELETE FROM ai_workspace_presentations WHERE user_id=NEW.user_id AND tenant_id=NEW.tenant_id;
 END IF; RETURN NEW; END $$;
CREATE TRIGGER ai_workspace_deleted_user_presentations_trigger AFTER UPDATE OF status ON iam_accounts FOR EACH ROW EXECUTE FUNCTION ai_workspace_deleted_user_presentations();
CREATE FUNCTION ai_workspace_presentation_version_immutable() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 RAISE EXCEPTION 'presentation versions are immutable' USING ERRCODE='23514'; END $$;
CREATE TRIGGER ai_workspace_presentation_version_immutable_trigger BEFORE UPDATE ON ai_workspace_presentation_versions FOR EACH ROW EXECUTE FUNCTION ai_workspace_presentation_version_immutable();
-- END workspace presentations.
UPDATE dai_schema_metadata SET version=55,updated_at=now() WHERE singleton AND version=54;
COMMIT;
