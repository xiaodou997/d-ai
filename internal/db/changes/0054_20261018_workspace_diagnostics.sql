-- from_version: 53
-- to_version: 54
-- created_at: 2026-10-18
-- description: owner consent for targeted diagnostics, private capture and access audit
BEGIN;
SELECT pg_advisory_xact_lock(82624001);
DO $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM dai_schema_metadata WHERE singleton AND version=53) THEN RAISE EXCEPTION 'expected D-AI schema version 53'; END IF;
END $$;
-- Workspace diagnostic consent.
ALTER TABLE ai_request_keys ADD COLUMN workspace_thread_id UUID REFERENCES ai_workspace_threads(id) ON DELETE SET NULL;
CREATE INDEX ai_request_keys_workspace_thread ON ai_request_keys(workspace_thread_id) WHERE workspace_thread_id IS NOT NULL;
CREATE FUNCTION ai_workspace_diagnostic_target_live(scope text, tenant text, owner_value text, kind text, target text) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT CASE kind
 WHEN 'thread' THEN EXISTS(SELECT 1 FROM ai_workspace_threads t WHERE t.id::text=target AND t.owner_scope=scope AND t.tenant_id=tenant AND COALESCE(t.user_id,'')=owner_value AND t.status='active')
 WHEN 'task' THEN EXISTS(SELECT 1 FROM ai_async_tasks t WHERE t.id::text=target AND t.tenant_id=tenant AND COALESCE(t.user_id,'')=owner_value AND (t.expires_at IS NULL OR t.expires_at>clock_timestamp()))
 WHEN 'file' THEN EXISTS(SELECT 1 FROM ai_workspace_files f WHERE f.id::text=target AND f.owner_scope=scope AND f.tenant_id=tenant AND f.owner_key=owner_value AND f.deleted_at IS NULL AND f.state='ready' AND (f.expires_at IS NULL OR f.expires_at>clock_timestamp()))
 WHEN 'artifact' THEN EXISTS(SELECT 1 FROM ai_workspace_artifacts a JOIN ai_workspace_files f ON f.id=a.file_id WHERE a.id::text=target AND a.owner_scope=scope AND a.tenant_id=tenant AND a.owner_key=owner_value AND a.deleted_at IS NULL AND f.deleted_at IS NULL AND f.state='ready' AND (f.expires_at IS NULL OR f.expires_at>clock_timestamp()))
 ELSE false END
$$;
CREATE TABLE ai_workspace_diagnostic_grants (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),owner_scope TEXT NOT NULL CHECK(owner_scope IN ('tenant','user')),
 tenant_id TEXT NOT NULL REFERENCES iam_tenants(tenant_id) ON DELETE CASCADE,
 owner_user_id TEXT,owner_key TEXT GENERATED ALWAYS AS (COALESCE(owner_user_id,'')) STORED,
 owner_user_type INTEGER GENERATED ALWAYS AS (CASE WHEN owner_scope='user' THEN 4 ELSE NULL END) STORED,
 created_by TEXT NOT NULL REFERENCES iam_accounts(user_id) ON DELETE CASCADE,
 grantee_admin_id TEXT NOT NULL REFERENCES iam_accounts(user_id) ON DELETE CASCADE,
 target_kind TEXT NOT NULL CHECK(target_kind IN ('thread','task','file','artifact')), target_id UUID NOT NULL,
 purpose TEXT NOT NULL CHECK(length(btrim(purpose)) BETWEEN 1 AND 240),
 revision BIGINT NOT NULL DEFAULT 1,created_at TIMESTAMPTZ NOT NULL DEFAULT now(),expires_at TIMESTAMPTZ NOT NULL,revoked_at TIMESTAMPTZ,
 CHECK((owner_scope='tenant' AND owner_user_id IS NULL) OR (owner_scope='user' AND owner_user_id IS NOT NULL AND owner_user_id=created_by)),
 CHECK(expires_at>created_at AND expires_at<=created_at+interval '1 hour'),
 FOREIGN KEY(owner_user_id,tenant_id,owner_user_type) REFERENCES iam_accounts(user_id,tenant_id,user_type) ON DELETE CASCADE,
 UNIQUE(id,owner_scope,tenant_id,owner_key)
);
CREATE INDEX ai_workspace_diagnostic_grants_owner ON ai_workspace_diagnostic_grants(owner_scope,tenant_id,owner_key,created_at DESC,id DESC);
CREATE INDEX ai_workspace_diagnostic_grants_admin ON ai_workspace_diagnostic_grants(grantee_admin_id,created_at DESC,id DESC);
CREATE INDEX ai_workspace_diagnostic_grants_target ON ai_workspace_diagnostic_grants(target_kind,target_id) WHERE revoked_at IS NULL;
CREATE TABLE ai_workspace_diagnostic_mutations (
 scope TEXT NOT NULL,key TEXT NOT NULL,fingerprint TEXT NOT NULL,
 actor_id TEXT NOT NULL REFERENCES iam_accounts(user_id) ON DELETE CASCADE,
 grant_id UUID NOT NULL REFERENCES ai_workspace_diagnostic_grants(id) ON DELETE CASCADE,
 result JSONB NOT NULL,PRIMARY KEY(scope,key)
);
CREATE TABLE ai_workspace_diagnostic_payloads (
 request_id TEXT PRIMARY KEY,owner_scope TEXT NOT NULL,tenant_id TEXT NOT NULL REFERENCES iam_tenants(tenant_id) ON DELETE CASCADE,
 owner_user_id TEXT,owner_key TEXT GENERATED ALWAYS AS (COALESCE(owner_user_id,'')) STORED,
 owner_user_type INTEGER GENERATED ALWAYS AS (CASE WHEN owner_scope='user' THEN 4 ELSE NULL END) STORED,
 content_gzip BYTEA NOT NULL CHECK(octet_length(content_gzip)<=1100000),created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 CHECK((owner_scope='tenant' AND owner_user_id IS NULL) OR (owner_scope='user' AND owner_user_id IS NOT NULL)),
 FOREIGN KEY(owner_user_id,tenant_id,owner_user_type) REFERENCES iam_accounts(user_id,tenant_id,user_type) ON DELETE CASCADE,
 UNIQUE(request_id,owner_scope,tenant_id,owner_key)
);
CREATE TABLE ai_workspace_diagnostic_captures (
 grant_id UUID NOT NULL,request_id TEXT NOT NULL,owner_scope TEXT NOT NULL,tenant_id TEXT NOT NULL,owner_key TEXT NOT NULL,
 PRIMARY KEY(grant_id,request_id),
 FOREIGN KEY(grant_id,owner_scope,tenant_id,owner_key) REFERENCES ai_workspace_diagnostic_grants(id,owner_scope,tenant_id,owner_key) ON DELETE CASCADE,
 FOREIGN KEY(request_id,owner_scope,tenant_id,owner_key) REFERENCES ai_workspace_diagnostic_payloads(request_id,owner_scope,tenant_id,owner_key) ON DELETE CASCADE
);
CREATE INDEX ai_workspace_diagnostic_captures_request ON ai_workspace_diagnostic_captures(request_id);
CREATE TABLE ai_workspace_content_access_events (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),grant_id UUID NOT NULL,
 owner_scope TEXT NOT NULL,tenant_id TEXT NOT NULL REFERENCES iam_tenants(tenant_id) ON DELETE CASCADE,
 owner_key TEXT NOT NULL,grantee_admin_id TEXT NOT NULL,actor_id TEXT NOT NULL,
 action TEXT NOT NULL CHECK(action IN ('grant','revoke','read','download','capture')),
 outcome TEXT NOT NULL CHECK(outcome IN ('allowed','denied')),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ai_workspace_content_access_events_owner ON ai_workspace_content_access_events(tenant_id,owner_scope,owner_key,created_at DESC,id DESC);
CREATE INDEX ai_workspace_content_access_events_admin ON ai_workspace_content_access_events(grantee_admin_id,created_at DESC,id DESC);
CREATE INDEX ai_workspace_content_access_events_expiry ON ai_workspace_content_access_events(created_at);
CREATE FUNCTION ai_workspace_diagnostic_grant_validate() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='INSERT' THEN
  IF NOT ai_workspace_diagnostic_target_live(NEW.owner_scope,NEW.tenant_id,COALESCE(NEW.owner_user_id,''),NEW.target_kind,NEW.target_id::text)
   OR NOT EXISTS(SELECT 1 FROM iam_accounts WHERE user_id=NEW.created_by AND tenant_id=NEW.tenant_id AND user_type=CASE WHEN NEW.owner_scope='user' THEN 4 ELSE 3 END AND status='active' AND credential_state='active')
   OR NOT EXISTS(SELECT 1 FROM iam_accounts WHERE user_id=NEW.grantee_admin_id AND user_type IN (1,2) AND tenant_id IS NULL AND status='active' AND credential_state='active') THEN
   RAISE EXCEPTION 'invalid diagnostic grant target or recipient' USING ERRCODE='23514'; END IF;
 ELSE
  IF ROW(NEW.id,NEW.owner_scope,NEW.tenant_id,NEW.owner_user_id,NEW.created_by,NEW.grantee_admin_id,NEW.target_kind,NEW.target_id,NEW.purpose,NEW.created_at,NEW.expires_at)
  IS DISTINCT FROM ROW(OLD.id,OLD.owner_scope,OLD.tenant_id,OLD.owner_user_id,OLD.created_by,OLD.grantee_admin_id,OLD.target_kind,OLD.target_id,OLD.purpose,OLD.created_at,OLD.expires_at)
  OR (OLD.revoked_at IS NOT NULL AND NEW.revoked_at IS DISTINCT FROM OLD.revoked_at) THEN
   RAISE EXCEPTION 'diagnostic consent is immutable' USING ERRCODE='23514'; END IF;
 END IF; RETURN NEW; END $$;
CREATE TRIGGER ai_workspace_diagnostic_grant_validate_trigger BEFORE INSERT OR UPDATE ON ai_workspace_diagnostic_grants FOR EACH ROW EXECUTE FUNCTION ai_workspace_diagnostic_grant_validate();
CREATE FUNCTION ai_workspace_diagnostic_active(g ai_workspace_diagnostic_grants) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT g.revoked_at IS NULL AND g.created_at<=clock_timestamp() AND g.expires_at>clock_timestamp()
 AND EXISTS(SELECT 1 FROM iam_tenants WHERE tenant_id=g.tenant_id AND status='active')
 AND EXISTS(SELECT 1 FROM iam_accounts WHERE user_id=g.created_by AND tenant_id=g.tenant_id AND user_type=CASE WHEN g.owner_scope='user' THEN 4 ELSE 3 END AND status='active' AND credential_state='active')
 AND EXISTS(SELECT 1 FROM iam_accounts WHERE user_id=g.grantee_admin_id AND user_type IN (1,2) AND tenant_id IS NULL AND status='active' AND credential_state='active')
 AND ai_workspace_diagnostic_target_live(g.owner_scope,g.tenant_id,g.owner_key,g.target_kind,g.target_id::text)
$$;
CREATE FUNCTION ai_workspace_diagnostic_request_matches(g ai_workspace_diagnostic_grants, request text) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM ai_request_keys k WHERE k.request_id=request AND k.tenant_id=g.tenant_id AND k.user_id=g.owner_key AND (
 (g.target_kind='thread' AND (k.workspace_thread_id=g.target_id OR EXISTS(SELECT 1 FROM ai_workspace_assistant_runs r WHERE r.request_id=k.request_id AND r.thread_id=g.target_id)))
 OR (g.target_kind='task' AND EXISTS(SELECT 1 FROM ai_async_tasks t WHERE t.id=g.target_id AND t.request_id=k.request_id AND t.tenant_id=k.tenant_id AND COALESCE(t.user_id,'')=k.user_id))))
$$;
CREATE FUNCTION ai_workspace_diagnostic_immutable() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'diagnostic evidence is immutable' USING ERRCODE='23514'; END $$;
CREATE TRIGGER ai_workspace_diagnostic_payload_immutable_trigger BEFORE UPDATE ON ai_workspace_diagnostic_payloads FOR EACH ROW EXECUTE FUNCTION ai_workspace_diagnostic_immutable();
CREATE TRIGGER ai_workspace_content_access_event_immutable_trigger BEFORE UPDATE ON ai_workspace_content_access_events FOR EACH ROW EXECUTE FUNCTION ai_workspace_diagnostic_immutable();
CREATE FUNCTION ai_workspace_deleted_user_diagnostics() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.status='deleted' AND OLD.status IS DISTINCT FROM NEW.status AND NEW.user_type=4 THEN
 DELETE FROM ai_workspace_diagnostic_grants WHERE owner_scope='user' AND owner_user_id=NEW.user_id AND tenant_id=NEW.tenant_id;
 DELETE FROM ai_workspace_diagnostic_payloads WHERE owner_scope='user' AND owner_user_id=NEW.user_id AND tenant_id=NEW.tenant_id;
 DELETE FROM ai_workspace_content_access_events WHERE owner_scope='user' AND owner_key=NEW.user_id AND tenant_id=NEW.tenant_id;
 END IF; RETURN NEW; END $$;
CREATE TRIGGER ai_workspace_deleted_user_diagnostics_trigger AFTER UPDATE OF status ON iam_accounts FOR EACH ROW EXECUTE FUNCTION ai_workspace_deleted_user_diagnostics();
CREATE FUNCTION ai_workspace_revoke_deleted_diagnostics() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_TABLE_NAME='ai_workspace_threads' THEN
  UPDATE ai_workspace_diagnostic_grants SET revoked_at=clock_timestamp(),revision=revision+1 WHERE target_kind='thread' AND target_id=NEW.id AND revoked_at IS NULL;
 ELSIF TG_TABLE_NAME='ai_workspace_files' THEN
  UPDATE ai_workspace_diagnostic_grants SET revoked_at=clock_timestamp(),revision=revision+1 WHERE revoked_at IS NULL AND ((target_kind='file' AND target_id=NEW.id) OR (target_kind='artifact' AND target_id IN (SELECT id FROM ai_workspace_artifacts WHERE file_id=NEW.id)));
 ELSIF TG_TABLE_NAME='ai_workspace_artifacts' THEN
  UPDATE ai_workspace_diagnostic_grants SET revoked_at=clock_timestamp(),revision=revision+1 WHERE target_kind='artifact' AND target_id=NEW.id AND revoked_at IS NULL;
 END IF; RETURN NEW; END $$;
CREATE TRIGGER ai_workspace_thread_diagnostic_delete AFTER UPDATE OF status ON ai_workspace_threads FOR EACH ROW WHEN (NEW.status='deleted') EXECUTE FUNCTION ai_workspace_revoke_deleted_diagnostics();
CREATE TRIGGER ai_workspace_file_diagnostic_delete AFTER UPDATE OF deleted_at ON ai_workspace_files FOR EACH ROW WHEN (NEW.deleted_at IS NOT NULL) EXECUTE FUNCTION ai_workspace_revoke_deleted_diagnostics();
CREATE TRIGGER ai_workspace_artifact_diagnostic_delete AFTER UPDATE OF deleted_at ON ai_workspace_artifacts FOR EACH ROW WHEN (NEW.deleted_at IS NOT NULL) EXECUTE FUNCTION ai_workspace_revoke_deleted_diagnostics();
-- END workspace diagnostic consent.
UPDATE dai_schema_metadata SET version=54,updated_at=now() WHERE singleton AND version=53;
COMMIT;
