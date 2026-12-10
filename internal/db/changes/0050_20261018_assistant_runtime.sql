-- from_version: 49
-- to_version: 50
-- created_at: 2026-10-18
-- description: immutable assistant sessions, durable runs and owner-only async tasks

BEGIN;
SELECT pg_advisory_xact_lock(82624001);
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM dai_schema_metadata WHERE singleton = TRUE AND version = 49) THEN
        RAISE EXCEPTION 'expected D-AI schema version 49';
    END IF;
END $$;

-- Assistant runtime schema.
ALTER TABLE ai_workspace_threads
    ADD COLUMN assistant_bound BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN assistant_id UUID,
    ADD COLUMN assistant_version_id UUID,
    ADD COLUMN assistant_values JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(assistant_values) = 'object'),
    ADD CONSTRAINT ai_workspace_assistant_binding_check CHECK (
        (assistant_id IS NULL) = (assistant_version_id IS NULL)
        AND (assistant_bound OR (assistant_id IS NULL AND assistant_values = '{}'::jsonb))
    ),
    ADD CONSTRAINT ai_workspace_assistant_version_fk FOREIGN KEY(assistant_id,assistant_version_id)
        REFERENCES ai_assistant_versions(assistant_id,id) ON DELETE SET NULL;

CREATE FUNCTION ai_workspace_assistant_binding_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.assistant_bound <> OLD.assistant_bound OR (OLD.assistant_bound AND (
        ROW(NEW.owner_scope,NEW.tenant_id,NEW.user_id,NEW.target_model_code,NEW.selected_group_id,NEW.assistant_values)
        IS DISTINCT FROM ROW(OLD.owner_scope,OLD.tenant_id,OLD.user_id,OLD.target_model_code,OLD.selected_group_id,OLD.assistant_values)
        OR (NEW.assistant_id IS NOT NULL AND ROW(NEW.assistant_id,NEW.assistant_version_id)
            IS DISTINCT FROM ROW(OLD.assistant_id,OLD.assistant_version_id))
    )) THEN
        RAISE EXCEPTION 'assistant session binding is immutable; create a new session' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER ai_workspace_assistant_binding_immutable_trigger BEFORE UPDATE ON ai_workspace_threads
    FOR EACH ROW EXECUTE FUNCTION ai_workspace_assistant_binding_immutable();

ALTER TABLE ai_async_tasks ADD COLUMN owner_only BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE ai_workspace_messages ADD CONSTRAINT ai_workspace_messages_thread_id_key UNIQUE(thread_id,id);

CREATE TABLE ai_workspace_assistant_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    thread_id UUID NOT NULL REFERENCES ai_workspace_threads(id) ON DELETE CASCADE,
    task_id UUID UNIQUE REFERENCES ai_async_tasks(id) ON DELETE SET NULL,
    request_id TEXT NOT NULL UNIQUE,
    -- Historical source IDs survive template deletion; they are never an access grant.
    assistant_id UUID NOT NULL,
    assistant_version_id UUID NOT NULL,
    user_message_id UUID NOT NULL,
    assistant_message_id UUID NOT NULL UNIQUE,
    status TEXT NOT NULL CHECK(status IN ('running','completed','failed','cancelled','interrupted')),
    caller_charge_micro BIGINT NOT NULL DEFAULT 0 CHECK(caller_charge_micro >= 0),
    error_code TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY(thread_id,user_message_id) REFERENCES ai_workspace_messages(thread_id,id) ON DELETE CASCADE,
    FOREIGN KEY(thread_id,assistant_message_id) REFERENCES ai_workspace_messages(thread_id,id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX ai_workspace_assistant_runs_one_active ON ai_workspace_assistant_runs(thread_id) WHERE status='running';
CREATE INDEX ai_workspace_assistant_runs_history ON ai_workspace_assistant_runs(thread_id,created_at DESC,id DESC);
-- END assistant runtime schema.

UPDATE dai_schema_metadata SET version = 50, updated_at = now() WHERE singleton = TRUE AND version = 49;
COMMIT;
