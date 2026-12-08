-- from_version: 48
-- to_version: 49
-- created_at: 2026-10-18
-- description: official assistant distribution, tenant version consent and immutable submissions

BEGIN;
SELECT pg_advisory_xact_lock(82624001);
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM dai_schema_metadata WHERE singleton = TRUE AND version = 48) THEN
        RAISE EXCEPTION 'expected D-AI schema version 48';
    END IF;
END
$$;

-- Assistant sharing schema.
ALTER TABLE ai_assistants
    ADD CONSTRAINT ai_assistants_id_scope_key UNIQUE (id,owner_scope),
    ADD CONSTRAINT ai_assistants_id_tenant_scope_key UNIQUE (id,tenant_id,owner_scope),
    ADD CONSTRAINT ai_assistants_submission_owner_key UNIQUE (id,tenant_id,owner_scope,owner_user_id);

CREATE TABLE ai_assistant_tenant_grants (
    assistant_id UUID NOT NULL,
    owner_scope TEXT GENERATED ALWAYS AS ('platform'::text) STORED,
    tenant_id TEXT NOT NULL REFERENCES iam_tenants(tenant_id) ON DELETE CASCADE,
    PRIMARY KEY(assistant_id,tenant_id),
    FOREIGN KEY(assistant_id,owner_scope) REFERENCES ai_assistants(id,owner_scope) ON DELETE CASCADE
);

CREATE TABLE ai_assistant_tenant_settings (
    assistant_id UUID NOT NULL,
    owner_scope TEXT GENERATED ALWAYS AS ('platform'::text) STORED,
    tenant_id TEXT NOT NULL REFERENCES iam_tenants(tenant_id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT false,
    accepted_version_id UUID,
    revision BIGINT NOT NULL CHECK(revision > 0),
    PRIMARY KEY(assistant_id,tenant_id),
    CHECK (NOT enabled OR accepted_version_id IS NOT NULL),
    FOREIGN KEY(assistant_id,owner_scope) REFERENCES ai_assistants(id,owner_scope) ON DELETE CASCADE,
    FOREIGN KEY(assistant_id,accepted_version_id) REFERENCES ai_assistant_versions(assistant_id,id)
        DEFERRABLE INITIALLY DEFERRED
);

CREATE TABLE ai_assistant_submissions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    source_assistant_id UUID NOT NULL,
    source_scope TEXT GENERATED ALWAYS AS ('user'::text) STORED,
    tenant_id TEXT NOT NULL REFERENCES iam_tenants(tenant_id) ON DELETE CASCADE,
    submitter_id TEXT NOT NULL,
    submitter_type INTEGER GENERATED ALWAYS AS (4) STORED,
    source_revision BIGINT NOT NULL CHECK(source_revision > 0),
    definition_snapshot JSONB NOT NULL CHECK(jsonb_typeof(definition_snapshot) = 'object'),
    status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','approved','rejected','withdrawn')),
    revision BIGINT NOT NULL DEFAULT 1 CHECK(revision > 0),
    reviewer_id TEXT,
    review_note TEXT NOT NULL DEFAULT '',
    resulting_assistant_id UUID,
    result_scope TEXT GENERATED ALWAYS AS ('tenant'::text) STORED,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((status = 'approved') = (resulting_assistant_id IS NOT NULL)),
    FOREIGN KEY(source_assistant_id,tenant_id,source_scope,submitter_id)
        REFERENCES ai_assistants(id,tenant_id,owner_scope,owner_user_id) ON DELETE CASCADE,
    FOREIGN KEY(submitter_id,tenant_id,submitter_type)
        REFERENCES iam_accounts(user_id,tenant_id,user_type) ON DELETE CASCADE,
    FOREIGN KEY(resulting_assistant_id,tenant_id,result_scope)
        REFERENCES ai_assistants(id,tenant_id,owner_scope) DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX ai_assistant_submissions_tenant_page ON ai_assistant_submissions(tenant_id,created_at DESC,id DESC);
CREATE INDEX ai_assistant_submissions_user_page ON ai_assistant_submissions(tenant_id,submitter_id,created_at DESC,id DESC);

CREATE FUNCTION ai_assistant_submission_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF ROW(NEW.id,NEW.source_assistant_id,NEW.tenant_id,NEW.submitter_id,NEW.source_revision,NEW.definition_snapshot,NEW.created_at)
        IS DISTINCT FROM ROW(OLD.id,OLD.source_assistant_id,OLD.tenant_id,OLD.submitter_id,OLD.source_revision,OLD.definition_snapshot,OLD.created_at)
        OR OLD.status <> 'pending'
        OR NEW.status NOT IN ('approved','rejected','withdrawn')
        OR NEW.revision <> OLD.revision + 1 THEN
        RAISE EXCEPTION 'assistant submission snapshot or final decision is immutable' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER ai_assistant_submission_immutable_trigger BEFORE UPDATE ON ai_assistant_submissions
    FOR EACH ROW EXECUTE FUNCTION ai_assistant_submission_immutable();
-- END assistant sharing schema.

UPDATE dai_schema_metadata SET version = 49, updated_at = now() WHERE singleton = TRUE AND version = 48;
COMMIT;
