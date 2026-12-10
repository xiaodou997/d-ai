-- from_version: 52
-- to_version: 53
-- created_at: 2026-10-18
-- description: personal projects, explicit artifact grants and trash lifecycle
BEGIN;
SELECT pg_advisory_xact_lock(82624001);
DO $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM dai_schema_metadata WHERE singleton AND version=52) THEN RAISE EXCEPTION 'expected D-AI schema version 52'; END IF;
END $$;
-- Workspace projects and grants.
CREATE TABLE ai_workspace_projects (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
 tenant_id TEXT NOT NULL REFERENCES iam_tenants(tenant_id) ON DELETE CASCADE,
 user_id TEXT NOT NULL, user_type INTEGER GENERATED ALWAYS AS (4) STORED,
 title TEXT NOT NULL CHECK(length(btrim(title)) BETWEEN 1 AND 120),
 state TEXT NOT NULL DEFAULT 'active' CHECK(state IN ('active','archived','deleted')),
 revision BIGINT NOT NULL DEFAULT 1 CHECK(revision>0),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(), deleted_at TIMESTAMPTZ,
 CHECK((state='deleted')=(deleted_at IS NOT NULL)),
 FOREIGN KEY(user_id,tenant_id,user_type) REFERENCES iam_accounts(user_id,tenant_id,user_type) ON DELETE CASCADE,
 UNIQUE(id,tenant_id,user_id)
);
CREATE INDEX ai_workspace_projects_trash ON ai_workspace_projects(deleted_at) WHERE deleted_at IS NOT NULL;
CREATE INDEX ai_workspace_projects_owner_page ON ai_workspace_projects(tenant_id,user_id,state,created_at DESC,id DESC);
ALTER TABLE ai_workspace_threads ADD CONSTRAINT ai_workspace_threads_project_owner_key UNIQUE(id,owner_scope,tenant_id,user_id);
ALTER TABLE ai_workspace_artifacts ADD CONSTRAINT ai_workspace_artifacts_project_owner_key UNIQUE(id,owner_scope,tenant_id,owner_key);
ALTER TABLE ai_workspace_artifacts ADD CONSTRAINT ai_workspace_artifacts_grant_file_key UNIQUE(id,file_id,owner_scope,tenant_id,owner_key);
CREATE TABLE ai_workspace_project_items (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(), project_id UUID NOT NULL,
 tenant_id TEXT NOT NULL, user_id TEXT NOT NULL, owner_scope TEXT NOT NULL DEFAULT 'user' CHECK(owner_scope='user'),
 thread_id UUID, artifact_id UUID, file_id UUID, created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 CHECK(num_nonnulls(thread_id,artifact_id,file_id)=1),
 FOREIGN KEY(project_id,tenant_id,user_id) REFERENCES ai_workspace_projects(id,tenant_id,user_id) ON DELETE CASCADE,
 FOREIGN KEY(thread_id,owner_scope,tenant_id,user_id) REFERENCES ai_workspace_threads(id,owner_scope,tenant_id,user_id) ON DELETE CASCADE,
 FOREIGN KEY(artifact_id,owner_scope,tenant_id,user_id) REFERENCES ai_workspace_artifacts(id,owner_scope,tenant_id,owner_key) ON DELETE CASCADE,
 FOREIGN KEY(file_id,owner_scope,tenant_id,user_id) REFERENCES ai_workspace_files(id,owner_scope,tenant_id,owner_key) ON DELETE CASCADE,
 UNIQUE(project_id,thread_id), UNIQUE(project_id,artifact_id), UNIQUE(project_id,file_id)
);
CREATE INDEX ai_workspace_project_items_page ON ai_workspace_project_items(project_id,created_at DESC,id DESC);
CREATE INDEX ai_workspace_project_items_thread ON ai_workspace_project_items(thread_id) WHERE thread_id IS NOT NULL;
CREATE INDEX ai_workspace_project_items_artifact ON ai_workspace_project_items(artifact_id) WHERE artifact_id IS NOT NULL;
CREATE INDEX ai_workspace_project_items_file ON ai_workspace_project_items(file_id) WHERE file_id IS NOT NULL;
CREATE TABLE ai_workspace_artifact_grants (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(), artifact_id UUID NOT NULL, file_id UUID NOT NULL,
 owner_scope TEXT NOT NULL DEFAULT 'user' CHECK(owner_scope='user'), tenant_id TEXT NOT NULL,
 grantor_user_id TEXT NOT NULL, grantee_user_id TEXT NOT NULL, grantee_user_type INTEGER GENERATED ALWAYS AS (4) STORED,
 origin_project_id UUID, revision BIGINT NOT NULL DEFAULT 1 CHECK(revision>0),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(), expires_at TIMESTAMPTZ NOT NULL, revoked_at TIMESTAMPTZ,
 CHECK(grantor_user_id<>grantee_user_id), CHECK(expires_at>created_at),
 FOREIGN KEY(artifact_id,file_id,owner_scope,tenant_id,grantor_user_id) REFERENCES ai_workspace_artifacts(id,file_id,owner_scope,tenant_id,owner_key) ON DELETE CASCADE,
 FOREIGN KEY(grantee_user_id,tenant_id,grantee_user_type) REFERENCES iam_accounts(user_id,tenant_id,user_type) ON DELETE CASCADE,
 FOREIGN KEY(origin_project_id,tenant_id,grantor_user_id) REFERENCES ai_workspace_projects(id,tenant_id,user_id) ON DELETE CASCADE
);
CREATE INDEX ai_workspace_artifact_grants_received ON ai_workspace_artifact_grants(tenant_id,grantee_user_id,created_at DESC,id DESC);
CREATE INDEX ai_workspace_artifact_grants_sent ON ai_workspace_artifact_grants(tenant_id,grantor_user_id,created_at DESC,id DESC);
CREATE INDEX ai_workspace_artifact_grants_artifact ON ai_workspace_artifact_grants(artifact_id);
CREATE INDEX ai_workspace_artifact_grants_project ON ai_workspace_artifact_grants(origin_project_id) WHERE origin_project_id IS NOT NULL;
CREATE TABLE ai_workspace_content_mutations (
 scope TEXT NOT NULL, key TEXT NOT NULL, fingerprint TEXT NOT NULL,
 tenant_id TEXT NOT NULL, user_id TEXT NOT NULL, user_type INTEGER GENERATED ALWAYS AS (4) STORED,
 result JSONB NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY(scope,key),
 FOREIGN KEY(user_id,tenant_id,user_type) REFERENCES iam_accounts(user_id,tenant_id,user_type) ON DELETE CASCADE
);
CREATE INDEX ai_workspace_content_mutations_owner ON ai_workspace_content_mutations(tenant_id,user_id);
CREATE INDEX ai_workspace_content_mutations_expiry ON ai_workspace_content_mutations(created_at);
CREATE FUNCTION ai_workspace_project_immutable() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF ROW(NEW.id,NEW.tenant_id,NEW.user_id,NEW.created_at) IS DISTINCT FROM ROW(OLD.id,OLD.tenant_id,OLD.user_id,OLD.created_at) THEN
 RAISE EXCEPTION 'project ownership is immutable' USING ERRCODE='23514'; END IF;
 RETURN NEW; END $$;
CREATE TRIGGER ai_workspace_project_immutable_trigger BEFORE UPDATE ON ai_workspace_projects FOR EACH ROW EXECUTE FUNCTION ai_workspace_project_immutable();
CREATE FUNCTION ai_workspace_grant_validate() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='UPDATE' THEN
  IF ROW(NEW.id,NEW.artifact_id,NEW.file_id,NEW.owner_scope,NEW.tenant_id,NEW.grantor_user_id,NEW.grantee_user_id,NEW.origin_project_id,NEW.created_at,NEW.expires_at)
   IS DISTINCT FROM ROW(OLD.id,OLD.artifact_id,OLD.file_id,OLD.owner_scope,OLD.tenant_id,OLD.grantor_user_id,OLD.grantee_user_id,OLD.origin_project_id,OLD.created_at,OLD.expires_at)
   OR (OLD.revoked_at IS NOT NULL AND NEW.revoked_at IS DISTINCT FROM OLD.revoked_at) THEN
   RAISE EXCEPTION 'grant bindings are immutable; issue a new grant' USING ERRCODE='23514'; END IF;
 ELSE
  IF NOT EXISTS(SELECT 1 FROM ai_workspace_files f JOIN ai_workspace_artifacts a ON a.file_id=f.id
   WHERE a.id=NEW.artifact_id AND f.id=NEW.file_id AND a.deleted_at IS NULL AND f.deleted_at IS NULL AND f.state='ready'
   AND (f.expires_at IS NULL OR NEW.expires_at<=f.expires_at)) THEN
   RAISE EXCEPTION 'grant requires a ready artifact within its deadline' USING ERRCODE='23514'; END IF;
  IF NEW.origin_project_id IS NOT NULL AND NOT EXISTS(SELECT 1 FROM ai_workspace_projects p JOIN ai_workspace_project_items i ON i.project_id=p.id
   WHERE p.id=NEW.origin_project_id AND p.state<>'deleted' AND i.artifact_id=NEW.artifact_id) THEN
   RAISE EXCEPTION 'grant requires an explicit project artifact' USING ERRCODE='23514'; END IF;
 END IF;
 RETURN NEW; END $$;
CREATE TRIGGER ai_workspace_grant_validate_trigger BEFORE INSERT OR UPDATE ON ai_workspace_artifact_grants FOR EACH ROW EXECUTE FUNCTION ai_workspace_grant_validate();
CREATE FUNCTION ai_workspace_revoke_deleted_content() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.deleted_at IS NOT NULL AND OLD.deleted_at IS NULL THEN
  IF TG_TABLE_NAME='ai_workspace_projects' THEN
   UPDATE ai_workspace_artifact_grants SET revoked_at=now(),revision=revision+1 WHERE origin_project_id=NEW.id AND revoked_at IS NULL;
  ELSIF TG_TABLE_NAME='ai_workspace_artifacts' THEN
   UPDATE ai_workspace_artifact_grants SET revoked_at=now(),revision=revision+1 WHERE artifact_id=NEW.id AND revoked_at IS NULL;
  ELSE
   UPDATE ai_workspace_artifact_grants SET revoked_at=now(),revision=revision+1 WHERE file_id=NEW.id AND revoked_at IS NULL;
  END IF;
 END IF; RETURN NEW; END $$;
CREATE TRIGGER ai_workspace_project_revoke_trigger AFTER UPDATE OF deleted_at ON ai_workspace_projects FOR EACH ROW EXECUTE FUNCTION ai_workspace_revoke_deleted_content();
CREATE TRIGGER ai_workspace_artifact_revoke_trigger AFTER UPDATE OF deleted_at ON ai_workspace_artifacts FOR EACH ROW EXECUTE FUNCTION ai_workspace_revoke_deleted_content();
CREATE TRIGGER ai_workspace_file_revoke_trigger AFTER UPDATE OF deleted_at ON ai_workspace_files FOR EACH ROW EXECUTE FUNCTION ai_workspace_revoke_deleted_content();
CREATE OR REPLACE FUNCTION ai_workspace_deleted_user_files() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.status='deleted' AND OLD.status IS DISTINCT FROM NEW.status AND NEW.user_type=4 THEN
 DELETE FROM ai_workspace_projects WHERE user_id=NEW.user_id AND tenant_id=NEW.tenant_id;
 DELETE FROM ai_workspace_files WHERE owner_scope='user' AND owner_user_id=NEW.user_id AND tenant_id=NEW.tenant_id;
 DELETE FROM ai_workspace_artifact_grants WHERE grantee_user_id=NEW.user_id AND tenant_id=NEW.tenant_id;
 DELETE FROM ai_workspace_content_mutations WHERE user_id=NEW.user_id AND tenant_id=NEW.tenant_id;
 END IF; RETURN NEW; END $$;
-- A historical origin is not an authorization grant and survives project purge.
ALTER TABLE ai_workspace_assistant_runs ADD COLUMN project_id UUID;
CREATE FUNCTION ai_workspace_run_project_validate() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='UPDATE' THEN
  IF NEW.project_id IS DISTINCT FROM OLD.project_id THEN RAISE EXCEPTION 'run project is immutable' USING ERRCODE='23514'; END IF;
 ELSIF NEW.project_id IS NOT NULL AND NOT EXISTS(
  SELECT 1 FROM ai_workspace_projects p JOIN ai_workspace_project_items i ON i.project_id=p.id
  JOIN ai_workspace_threads t ON t.id=i.thread_id
  WHERE p.id=NEW.project_id AND p.state='active' AND t.id=NEW.thread_id AND t.status='active'
 ) THEN RAISE EXCEPTION 'run requires an active owned project session' USING ERRCODE='23514';
 END IF; RETURN NEW; END $$;
CREATE TRIGGER ai_workspace_run_project_validate_trigger BEFORE INSERT OR UPDATE ON ai_workspace_assistant_runs FOR EACH ROW EXECUTE FUNCTION ai_workspace_run_project_validate();
-- END workspace projects and grants.
UPDATE dai_schema_metadata SET version=53,updated_at=now() WHERE singleton AND version=52;
COMMIT;
