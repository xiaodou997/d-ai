-- from_version: 50
-- to_version: 51
-- created_at: 2026-10-18
-- description: private durable workspace files and saved artifact versions

BEGIN;
SELECT pg_advisory_xact_lock(82624001);
DO $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM dai_schema_metadata WHERE singleton AND version=50) THEN RAISE EXCEPTION 'expected D-AI schema version 50'; END IF;
END $$;
-- Workspace persistent assets.
CREATE TABLE ai_workspace_files (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
 owner_scope TEXT NOT NULL CHECK(owner_scope IN ('tenant','user')),
 tenant_id TEXT NOT NULL REFERENCES iam_tenants(tenant_id) ON DELETE CASCADE,
 owner_user_id TEXT,
 owner_user_type INTEGER GENERATED ALWAYS AS (CASE WHEN owner_scope='user' THEN 4 ELSE NULL END) STORED,
 owner_key TEXT GENERATED ALWAYS AS (COALESCE(owner_user_id,'')) STORED,
 name TEXT NOT NULL, content_type TEXT NOT NULL, size_bytes BIGINT NOT NULL CHECK(size_bytes>0),
 checksum TEXT NOT NULL CHECK(checksum ~ '^[a-f0-9]{64}$'),
 state TEXT NOT NULL DEFAULT 'uploading' CHECK(state IN ('uploading','pending','processing','ready','failed')),
 width INTEGER NOT NULL DEFAULT 0, height INTEGER NOT NULL DEFAULT 0,
 mutation_scope TEXT NOT NULL, mutation_key TEXT NOT NULL, fingerprint TEXT NOT NULL,
 lease_id UUID, lease_until TIMESTAMPTZ, attempts INTEGER NOT NULL DEFAULT 0,
 available_at TIMESTAMPTZ NOT NULL DEFAULT now(), created_at TIMESTAMPTZ NOT NULL DEFAULT now(), deleted_at TIMESTAMPTZ,
 CHECK((owner_scope='tenant' AND owner_user_id IS NULL) OR (owner_scope='user' AND owner_user_id IS NOT NULL)),
 FOREIGN KEY(owner_user_id,tenant_id,owner_user_type) REFERENCES iam_accounts(user_id,tenant_id,user_type) ON DELETE CASCADE,
 UNIQUE(mutation_scope,mutation_key), UNIQUE(id,owner_scope,tenant_id,owner_key)
);
CREATE INDEX ai_workspace_files_owner_page ON ai_workspace_files(owner_scope,tenant_id,owner_key,created_at DESC,id DESC);
CREATE INDEX ai_workspace_files_work ON ai_workspace_files(available_at,lease_until) WHERE state<>'ready' AND deleted_at IS NULL;
CREATE TABLE ai_workspace_artifacts (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
 file_id UUID NOT NULL UNIQUE,
 owner_scope TEXT NOT NULL, tenant_id TEXT NOT NULL, owner_key TEXT NOT NULL,
 kind TEXT NOT NULL CHECK(kind IN ('text','image')),
 source_kind TEXT NOT NULL CHECK(source_kind IN ('message','image_task')),source_id UUID NOT NULL,output_index INTEGER NOT NULL CHECK(output_index>=0),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),deleted_at TIMESTAMPTZ,
 FOREIGN KEY(file_id,owner_scope,tenant_id,owner_key) REFERENCES ai_workspace_files(id,owner_scope,tenant_id,owner_key) ON DELETE CASCADE
);
CREATE INDEX ai_workspace_artifacts_owner_page ON ai_workspace_artifacts(owner_scope,tenant_id,owner_key,created_at DESC,id DESC);
CREATE FUNCTION ai_workspace_file_immutable() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF ROW(NEW.id,NEW.owner_scope,NEW.tenant_id,NEW.owner_user_id,NEW.name,NEW.content_type,NEW.size_bytes,NEW.checksum,NEW.mutation_scope,NEW.mutation_key,NEW.fingerprint)
 IS DISTINCT FROM ROW(OLD.id,OLD.owner_scope,OLD.tenant_id,OLD.owner_user_id,OLD.name,OLD.content_type,OLD.size_bytes,OLD.checksum,OLD.mutation_scope,OLD.mutation_key,OLD.fingerprint) THEN
 RAISE EXCEPTION 'file contents and ownership are immutable' USING ERRCODE='23514'; END IF; RETURN NEW; END $$;
CREATE TRIGGER ai_workspace_file_immutable_trigger BEFORE UPDATE ON ai_workspace_files FOR EACH ROW EXECUTE FUNCTION ai_workspace_file_immutable();
CREATE FUNCTION ai_workspace_artifact_immutable() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF ROW(NEW.id,NEW.file_id,NEW.owner_scope,NEW.tenant_id,NEW.owner_key,NEW.kind,NEW.source_kind,NEW.source_id,NEW.output_index)
 IS DISTINCT FROM ROW(OLD.id,OLD.file_id,OLD.owner_scope,OLD.tenant_id,OLD.owner_key,OLD.kind,OLD.source_kind,OLD.source_id,OLD.output_index) THEN
 RAISE EXCEPTION 'saved artifact version is immutable' USING ERRCODE='23514'; END IF; RETURN NEW; END $$;
CREATE TRIGGER ai_workspace_artifact_immutable_trigger BEFORE UPDATE ON ai_workspace_artifacts FOR EACH ROW EXECUTE FUNCTION ai_workspace_artifact_immutable();
-- No owner FK: deletion of an account must leave durable work to remove its bytes.
CREATE TABLE ai_workspace_file_garbage (file_id UUID PRIMARY KEY,available_at TIMESTAMPTZ NOT NULL DEFAULT now()+interval '1 hour',lease_id UUID,lease_until TIMESTAMPTZ);
CREATE FUNCTION ai_workspace_queue_file_garbage() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 INSERT INTO ai_workspace_file_garbage(file_id) VALUES(OLD.id) ON CONFLICT DO NOTHING; RETURN OLD; END $$;
CREATE TRIGGER ai_workspace_queue_file_garbage_trigger AFTER DELETE ON ai_workspace_files FOR EACH ROW EXECUTE FUNCTION ai_workspace_queue_file_garbage();
ALTER TABLE file_assets ADD COLUMN private_web BOOLEAN NOT NULL DEFAULT false, ADD COLUMN web_task_id UUID REFERENCES ai_async_tasks(id) ON DELETE SET NULL;
CREATE INDEX file_assets_web_task ON file_assets(web_task_id) WHERE private_web;
CREATE TABLE ai_workspace_private_legacy_media (asset_id TEXT PRIMARY KEY);
CREATE INDEX ai_workspace_files_deleted ON ai_workspace_files(deleted_at) WHERE deleted_at IS NOT NULL;
CREATE INDEX ai_workspace_artifacts_deleted ON ai_workspace_artifacts(deleted_at) WHERE deleted_at IS NOT NULL;
CREATE FUNCTION ai_workspace_deleted_user_files() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.status='deleted' AND OLD.status IS DISTINCT FROM NEW.status AND NEW.user_type=4 THEN
 DELETE FROM ai_workspace_files WHERE owner_scope='user' AND owner_user_id=NEW.user_id AND tenant_id=NEW.tenant_id;
 END IF; RETURN NEW; END $$;
CREATE TRIGGER ai_workspace_deleted_user_files_trigger AFTER UPDATE OF status ON iam_accounts FOR EACH ROW EXECUTE FUNCTION ai_workspace_deleted_user_files();
-- END workspace persistent assets.

WITH refs AS (
 SELECT t.id,t.created_at,t.completed_at,item FROM ai_async_tasks t
 CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(t.result_payload->'data')='array' THEN t.result_payload->'data' ELSE '[]'::jsonb END || CASE WHEN jsonb_typeof(t.result_payload->'assets')='array' THEN t.result_payload->'assets' ELSE '[]'::jsonb END) item
 WHERE t.task_type IN ('console.images.generation','console.images.edit')
 AND EXISTS(SELECT 1 FROM iam_tenants x WHERE x.tenant_id=t.tenant_id)
 AND (COALESCE(t.user_id,'')='' OR EXISTS(SELECT 1 FROM iam_accounts u WHERE u.tenant_id=t.tenant_id AND u.user_id=t.user_id AND u.user_type=4))
)
UPDATE file_assets f SET private_web=true,web_task_id=r.id FROM refs r
 WHERE (r.item->>'asset_ref'='media://'||f.id::text OR r.item->>'id'='media://'||f.id::text)
 AND f.created_at>=r.created_at AND f.created_at<=COALESCE(r.completed_at,now())
 AND EXISTS(SELECT 1 FROM file_access_links l
   CROSS JOIN LATERAL jsonb_each_text(CASE WHEN jsonb_typeof(r.item)='object' THEN r.item ELSE '{}'::jsonb END) link
   WHERE l.asset_id=f.id AND link.key IN ('url','original_url','preview_url','display_url')
   AND l.token_hash=sha256(convert_to(substring(link.value from '/v1/files/content/([^/?#]+)'),'UTF8')));

DELETE FROM file_access_links l USING file_assets f WHERE l.asset_id=f.id AND f.private_web;
INSERT INTO ai_workspace_private_legacy_media(asset_id)
 SELECT DISTINCT substring(link.value from '/runtime/v1/images/assets/([^/?#]+)')
 FROM ai_async_tasks t
 CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(t.result_payload->'data')='array' THEN t.result_payload->'data' ELSE '[]'::jsonb END || CASE WHEN jsonb_typeof(t.result_payload->'assets')='array' THEN t.result_payload->'assets' ELSE '[]'::jsonb END) item
 CROSS JOIN LATERAL jsonb_each_text(CASE WHEN jsonb_typeof(item)='object' THEN item ELSE '{}'::jsonb END) link
 WHERE t.task_type IN ('console.images.generation','console.images.edit')
 AND link.key IN ('url','original_url','preview_url','display_url')
 AND substring(link.value from '/runtime/v1/images/assets/([^/?#]+)') IS NOT NULL
 ON CONFLICT DO NOTHING;
UPDATE ai_async_tasks SET owner_only=true WHERE task_type IN ('console.images.generation','console.images.edit');

UPDATE dai_schema_metadata SET version=51,updated_at=now() WHERE singleton AND version=50;
COMMIT;
