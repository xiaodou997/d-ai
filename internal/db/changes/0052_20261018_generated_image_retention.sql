-- from_version: 51
-- to_version: 52
-- created_at: 2026-10-18
-- description: bounded generated image retention including saved artifacts
BEGIN;
SELECT pg_advisory_xact_lock(82624001);
DO $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM dai_schema_metadata WHERE singleton AND version=51) THEN RAISE EXCEPTION 'expected D-AI schema version 51'; END IF;
END $$;
-- Generated image retention structure.
ALTER TABLE ai_workspace_files ADD COLUMN expires_at TIMESTAMPTZ;
CREATE INDEX ai_workspace_files_expiry ON ai_workspace_files(expires_at) WHERE expires_at IS NOT NULL;
INSERT INTO sys_settings(key,value) VALUES('generated_image_retention','{"hours":24}') ON CONFLICT DO NOTHING;
-- END generated image retention structure.

-- Existing generated images receive the default cap. Uploads and text are untouched.
UPDATE ai_async_tasks SET expires_at=LEAST(COALESCE(expires_at,created_at+interval '24 hours'),created_at+interval '24 hours')
 WHERE task_type IN ('console.images.generation','console.images.edit','api.images.generation','api.images.edit');
UPDATE file_assets f SET expires_at=LEAST(f.expires_at,COALESCE((SELECT t.expires_at FROM ai_async_tasks t WHERE t.id=f.web_task_id),f.created_at+interval '24 hours')) WHERE f.private_web OR f.content_type LIKE 'image/%';
UPDATE file_access_links l SET expires_at=LEAST(l.expires_at,f.expires_at) FROM file_assets f WHERE f.id=l.asset_id AND f.private_web;
UPDATE ai_workspace_files f SET expires_at=LEAST(f.created_at+interval '24 hours',COALESCE((SELECT t.expires_at FROM ai_async_tasks t WHERE t.id=a.source_id),f.created_at+interval '24 hours'))
 FROM ai_workspace_artifacts a WHERE a.file_id=f.id AND a.source_kind='image_task';

-- Generated image retention constraints.
CREATE FUNCTION ai_workspace_file_expiry_immutable() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.expires_at IS DISTINCT FROM OLD.expires_at THEN RAISE EXCEPTION 'file expiration is immutable' USING ERRCODE='23514'; END IF; RETURN NEW; END $$;
CREATE TRIGGER ai_workspace_file_expiry_immutable_trigger BEFORE UPDATE ON ai_workspace_files FOR EACH ROW EXECUTE FUNCTION ai_workspace_file_expiry_immutable();
CREATE FUNCTION ai_workspace_artifact_expiry_required() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.source_kind='image_task' AND NOT EXISTS(SELECT 1 FROM ai_workspace_files f WHERE f.id=NEW.file_id AND f.expires_at IS NOT NULL) THEN
 RAISE EXCEPTION 'generated image requires an expiration' USING ERRCODE='23514'; END IF; RETURN NEW; END $$;
CREATE TRIGGER ai_workspace_artifact_expiry_required_trigger BEFORE INSERT ON ai_workspace_artifacts FOR EACH ROW EXECUTE FUNCTION ai_workspace_artifact_expiry_required();
CREATE OR REPLACE FUNCTION ai_workspace_queue_file_garbage() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 INSERT INTO ai_workspace_file_garbage(file_id,available_at) VALUES(OLD.id,CASE WHEN OLD.expires_at IS NOT NULL THEN GREATEST(now()+interval '1 minute',COALESCE(OLD.lease_until,now())) ELSE now()+interval '1 hour' END) ON CONFLICT DO NOTHING; RETURN OLD; END $$;
-- END generated image retention constraints.
UPDATE dai_schema_metadata SET version=52,updated_at=now() WHERE singleton AND version=51;
COMMIT;
