-- from_version: 47
-- to_version: 48
-- created_at: 2026-10-18
-- description: add owned assistants, editable drafts, immutable versions and mutation replay

BEGIN;
SELECT pg_advisory_xact_lock(82624001);
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM dai_schema_metadata WHERE singleton = TRUE AND version = 47) THEN
        RAISE EXCEPTION 'expected D-AI schema version 47';
    END IF;
END
$$;

-- Assistant schema and initial content (also present in the full baseline).
ALTER TABLE iam_accounts ADD CONSTRAINT iam_accounts_workspace_owner_key UNIQUE (user_id, tenant_id, user_type);

CREATE TABLE ai_assistants (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_scope TEXT NOT NULL CHECK (owner_scope IN ('platform','tenant','user')),
    tenant_id TEXT REFERENCES iam_tenants(tenant_id) ON DELETE CASCADE,
    owner_user_id TEXT,
    owner_user_type INTEGER GENERATED ALWAYS AS (CASE WHEN owner_scope = 'user' THEN 4 ELSE NULL END) STORED,
    lifecycle TEXT NOT NULL DEFAULT 'active' CHECK (lifecycle IN ('active','disabled','archived')),
    audience TEXT NOT NULL CHECK (audience IN ('private','tenant','all_tenants','selected_tenants')),
    allow_copy BOOLEAN NOT NULL DEFAULT false,
    revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
    current_version_id UUID,
    published_draft_revision BIGINT NOT NULL DEFAULT 0 CHECK (published_draft_revision >= 0),
    created_by TEXT NOT NULL,
    updated_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT ai_assistants_owner_check CHECK (
        (owner_scope = 'platform' AND tenant_id IS NULL AND owner_user_id IS NULL AND audience IN ('all_tenants','selected_tenants')) OR
        (owner_scope = 'tenant' AND tenant_id IS NOT NULL AND owner_user_id IS NULL AND audience = 'tenant') OR
        (owner_scope = 'user' AND tenant_id IS NOT NULL AND owner_user_id IS NOT NULL AND audience = 'private')
    ),
    CONSTRAINT ai_assistants_user_owner_fk FOREIGN KEY (owner_user_id,tenant_id,owner_user_type)
        REFERENCES iam_accounts(user_id,tenant_id,user_type) ON DELETE CASCADE
);
CREATE INDEX ai_assistants_owner_page ON ai_assistants(owner_scope,tenant_id,owner_user_id,created_at DESC,id DESC);

CREATE TABLE ai_assistant_drafts (
    assistant_id UUID PRIMARY KEY REFERENCES ai_assistants(id) ON DELETE CASCADE,
    revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
    definition JSONB NOT NULL CHECK (jsonb_typeof(definition) = 'object')
);

CREATE TABLE ai_assistant_versions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    assistant_id UUID NOT NULL REFERENCES ai_assistants(id) ON DELETE CASCADE,
    version_no BIGINT NOT NULL CHECK (version_no > 0),
    draft_revision BIGINT NOT NULL CHECK (draft_revision > 0),
    definition JSONB NOT NULL CHECK (jsonb_typeof(definition) = 'object'),
    change_note TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at TIMESTAMPTZ,
    UNIQUE(assistant_id,id),
    UNIQUE(assistant_id,version_no),
    UNIQUE(assistant_id,draft_revision)
);
CREATE INDEX ai_assistant_versions_page ON ai_assistant_versions(assistant_id,created_at DESC,id DESC);
ALTER TABLE ai_assistants ADD CONSTRAINT ai_assistants_current_version_fk
    FOREIGN KEY (id,current_version_id) REFERENCES ai_assistant_versions(assistant_id,id)
    DEFERRABLE INITIALLY DEFERRED;

CREATE FUNCTION ai_assistant_version_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF ROW(NEW.id,NEW.assistant_id,NEW.version_no,NEW.draft_revision,NEW.definition,NEW.change_note,NEW.created_by,NEW.created_at)
        IS DISTINCT FROM ROW(OLD.id,OLD.assistant_id,OLD.version_no,OLD.draft_revision,OLD.definition,OLD.change_note,OLD.created_by,OLD.created_at)
        OR (OLD.revoked_at IS NOT NULL AND NEW.revoked_at IS DISTINCT FROM OLD.revoked_at) THEN
        RAISE EXCEPTION 'assistant version content is immutable' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER ai_assistant_version_immutable_trigger BEFORE UPDATE ON ai_assistant_versions
    FOR EACH ROW EXECUTE FUNCTION ai_assistant_version_immutable();

CREATE TABLE ai_workspace_mutations (
    scope TEXT NOT NULL CHECK (length(scope) = 64),
    request_key TEXT NOT NULL CHECK (length(request_key) BETWEEN 1 AND 128),
    fingerprint TEXT NOT NULL CHECK (length(fingerprint) = 64),
    actor_user_id TEXT NOT NULL REFERENCES iam_accounts(user_id) ON DELETE CASCADE,
    tenant_id TEXT REFERENCES iam_tenants(tenant_id) ON DELETE CASCADE,
    resource_id UUID NOT NULL REFERENCES ai_assistants(id) ON DELETE CASCADE,
    result JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY(scope,request_key)
);

-- Initial assistants are inserted by migration only. Application startup never
-- reseeds them or overwrites a maintainer's later edits. Tenant enablement is
-- deliberately absent; publication does not grant runtime access by itself.

INSERT INTO ai_assistants(id,owner_scope,audience,allow_copy,current_version_id,published_draft_revision,created_by,updated_by) VALUES('48a00000-0000-4000-8000-000000000001','platform','all_tenants',true,'48b00000-0000-4000-8000-000000000001',1,'system:lanmiao','system:lanmiao');
INSERT INTO ai_assistant_drafts(assistant_id,definition) VALUES('48a00000-0000-4000-8000-000000000001','{"name": "写作润色", "description": "改善表达，保留原意。", "icon": "sparkles", "category": "writing", "inputs": [{"name": "content", "label": "内容", "type": "long_text", "required": true}], "instructions": "请润色以下内容，保留事实与原意，直接输出修改后的文字：\n{{content}}", "example_input": "", "output_mode": "chat"}'::jsonb);
INSERT INTO ai_assistant_versions(id,assistant_id,version_no,draft_revision,definition,change_note,created_by) VALUES('48b00000-0000-4000-8000-000000000001','48a00000-0000-4000-8000-000000000001',1,1,'{"name": "写作润色", "description": "改善表达，保留原意。", "icon": "sparkles", "category": "writing", "inputs": [{"name": "content", "label": "内容", "type": "long_text", "required": true}], "instructions": "请润色以下内容，保留事实与原意，直接输出修改后的文字：\n{{content}}", "example_input": "", "output_mode": "chat"}'::jsonb,'初始版本','system:lanmiao');
INSERT INTO ai_assistants(id,owner_scope,audience,allow_copy,current_version_id,published_draft_revision,created_by,updated_by) VALUES('48a00000-0000-4000-8000-000000000002','platform','all_tenants',true,'48b00000-0000-4000-8000-000000000002',1,'system:lanmiao','system:lanmiao');
INSERT INTO ai_assistant_drafts(assistant_id,definition) VALUES('48a00000-0000-4000-8000-000000000002','{"name": "翻译", "description": "自然、准确地翻译文字。", "icon": "sparkles", "category": "language", "inputs": [{"name": "content", "label": "内容", "type": "long_text", "required": true}], "instructions": "将以下内容翻译成自然的中文；若原文是中文则翻译成英文。保留事实与语气：\n{{content}}", "example_input": "", "output_mode": "chat"}'::jsonb);
INSERT INTO ai_assistant_versions(id,assistant_id,version_no,draft_revision,definition,change_note,created_by) VALUES('48b00000-0000-4000-8000-000000000002','48a00000-0000-4000-8000-000000000002',1,1,'{"name": "翻译", "description": "自然、准确地翻译文字。", "icon": "sparkles", "category": "language", "inputs": [{"name": "content", "label": "内容", "type": "long_text", "required": true}], "instructions": "将以下内容翻译成自然的中文；若原文是中文则翻译成英文。保留事实与语气：\n{{content}}", "example_input": "", "output_mode": "chat"}'::jsonb,'初始版本','system:lanmiao');
INSERT INTO ai_assistants(id,owner_scope,audience,allow_copy,current_version_id,published_draft_revision,created_by,updated_by) VALUES('48a00000-0000-4000-8000-000000000003','platform','all_tenants',true,'48b00000-0000-4000-8000-000000000003',1,'system:lanmiao','system:lanmiao');
INSERT INTO ai_assistant_drafts(assistant_id,definition) VALUES('48a00000-0000-4000-8000-000000000003','{"name": "学习讲解", "description": "用例子讲清楚一个概念。", "icon": "sparkles", "category": "learning", "inputs": [{"name": "content", "label": "内容", "type": "long_text", "required": true}], "instructions": "请循序渐进地讲解以下主题，并给出一个具体例子。不确定的内容请明确说明：\n{{content}}", "example_input": "", "output_mode": "chat"}'::jsonb);
INSERT INTO ai_assistant_versions(id,assistant_id,version_no,draft_revision,definition,change_note,created_by) VALUES('48b00000-0000-4000-8000-000000000003','48a00000-0000-4000-8000-000000000003',1,1,'{"name": "学习讲解", "description": "用例子讲清楚一个概念。", "icon": "sparkles", "category": "learning", "inputs": [{"name": "content", "label": "内容", "type": "long_text", "required": true}], "instructions": "请循序渐进地讲解以下主题，并给出一个具体例子。不确定的内容请明确说明：\n{{content}}", "example_input": "", "output_mode": "chat"}'::jsonb,'初始版本','system:lanmiao');
INSERT INTO ai_assistants(id,owner_scope,audience,allow_copy,current_version_id,published_draft_revision,created_by,updated_by) VALUES('48a00000-0000-4000-8000-000000000004','platform','all_tenants',true,'48b00000-0000-4000-8000-000000000004',1,'system:lanmiao','system:lanmiao');
INSERT INTO ai_assistant_drafts(assistant_id,definition) VALUES('48a00000-0000-4000-8000-000000000004','{"name": "周报整理", "description": "把工作记录整理成周报。", "icon": "sparkles", "category": "writing", "inputs": [{"name": "content", "label": "内容", "type": "long_text", "required": true}], "instructions": "将以下记录整理为本周进展、遇到的问题、下周计划。不编造未提供的事实：\n{{content}}", "example_input": "", "output_mode": "chat"}'::jsonb);
INSERT INTO ai_assistant_versions(id,assistant_id,version_no,draft_revision,definition,change_note,created_by) VALUES('48b00000-0000-4000-8000-000000000004','48a00000-0000-4000-8000-000000000004',1,1,'{"name": "周报整理", "description": "把工作记录整理成周报。", "icon": "sparkles", "category": "writing", "inputs": [{"name": "content", "label": "内容", "type": "long_text", "required": true}], "instructions": "将以下记录整理为本周进展、遇到的问题、下周计划。不编造未提供的事实：\n{{content}}", "example_input": "", "output_mode": "chat"}'::jsonb,'初始版本','system:lanmiao');
INSERT INTO ai_assistants(id,owner_scope,audience,allow_copy,current_version_id,published_draft_revision,created_by,updated_by) VALUES('48a00000-0000-4000-8000-000000000005','platform','all_tenants',true,'48b00000-0000-4000-8000-000000000005',1,'system:lanmiao','system:lanmiao');
INSERT INTO ai_assistant_drafts(assistant_id,definition) VALUES('48a00000-0000-4000-8000-000000000005','{"name": "资料总结", "description": "提炼所提供文字的要点。", "icon": "sparkles", "category": "learning", "inputs": [{"name": "content", "label": "内容", "type": "long_text", "required": true}], "instructions": "仅根据以下资料总结要点，保留关键事实，并标明信息缺失之处：\n{{content}}", "example_input": "", "output_mode": "chat"}'::jsonb);
INSERT INTO ai_assistant_versions(id,assistant_id,version_no,draft_revision,definition,change_note,created_by) VALUES('48b00000-0000-4000-8000-000000000005','48a00000-0000-4000-8000-000000000005',1,1,'{"name": "资料总结", "description": "提炼所提供文字的要点。", "icon": "sparkles", "category": "learning", "inputs": [{"name": "content", "label": "内容", "type": "long_text", "required": true}], "instructions": "仅根据以下资料总结要点，保留关键事实，并标明信息缺失之处：\n{{content}}", "example_input": "", "output_mode": "chat"}'::jsonb,'初始版本','system:lanmiao');
INSERT INTO ai_assistants(id,owner_scope,audience,allow_copy,current_version_id,published_draft_revision,created_by,updated_by) VALUES('48a00000-0000-4000-8000-000000000006','platform','all_tenants',true,'48b00000-0000-4000-8000-000000000006',1,'system:lanmiao','system:lanmiao');
INSERT INTO ai_assistant_drafts(assistant_id,definition) VALUES('48a00000-0000-4000-8000-000000000006','{"name": "生图提示词", "description": "把想法整理成可编辑的生图描述。", "icon": "sparkles", "category": "image", "inputs": [{"name": "content", "label": "内容", "type": "long_text", "required": true}], "instructions": "根据以下创作意图生成一段清晰的生图提示词，包含主体、构图、光线与风格。只输出提示词，不执行生图：\n{{content}}", "example_input": "", "output_mode": "image_prompt"}'::jsonb);
INSERT INTO ai_assistant_versions(id,assistant_id,version_no,draft_revision,definition,change_note,created_by) VALUES('48b00000-0000-4000-8000-000000000006','48a00000-0000-4000-8000-000000000006',1,1,'{"name": "生图提示词", "description": "把想法整理成可编辑的生图描述。", "icon": "sparkles", "category": "image", "inputs": [{"name": "content", "label": "内容", "type": "long_text", "required": true}], "instructions": "根据以下创作意图生成一段清晰的生图提示词，包含主体、构图、光线与风格。只输出提示词，不执行生图：\n{{content}}", "example_input": "", "output_mode": "image_prompt"}'::jsonb,'初始版本','system:lanmiao');

-- END assistant schema and initial content.

UPDATE dai_schema_metadata SET version = 48, updated_at = now() WHERE singleton = TRUE AND version = 47;
COMMIT;
