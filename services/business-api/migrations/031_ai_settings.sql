-- The business API decrypts credentials only for an active member's AI request.
CREATE TABLE IF NOT EXISTS workspace_ai_settings (
    workspace_id uuid PRIMARY KEY REFERENCES workspaces(id),
    provider text NOT NULL CHECK (provider IN ('openai','deepseek')),
    model text NOT NULL CHECK (model ~ '^[A-Za-z0-9][A-Za-z0-9._:-]{0,99}$'),
    sealed_key bytea NOT NULL CHECK (octet_length(sealed_key) BETWEEN 44 AND 540)
);
ALTER TABLE workspace_ai_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_ai_settings FORCE ROW LEVEL SECURITY;
REVOKE ALL ON workspace_ai_settings FROM PUBLIC, umnia_business;
GRANT SELECT, INSERT, UPDATE, DELETE ON workspace_ai_settings TO umnia_business;

CREATE OR REPLACE FUNCTION app.can_manage_ai(ws uuid)
RETURNS boolean LANGUAGE sql STABLE SECURITY INVOKER SET search_path=pg_catalog,pg_temp AS $$
    SELECT EXISTS (SELECT 1 FROM public.membership_roles
        WHERE workspace_id=ws AND subject_id=NULLIF(current_setting('app.current_subject_id',true),'')::uuid
        AND role IN ('owner','manager'));
$$;
REVOKE ALL ON FUNCTION app.can_manage_ai(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.can_manage_ai(uuid) TO umnia_business;

DROP POLICY IF EXISTS read_ai ON workspace_ai_settings;
CREATE POLICY read_ai ON workspace_ai_settings FOR SELECT TO umnia_business USING (
    workspace_id=NULLIF(current_setting('app.current_workspace_id',true),'')::uuid
    AND app.is_member(workspace_id,NULLIF(current_setting('app.current_subject_id',true),'')::uuid));
DROP POLICY IF EXISTS manage_ai ON workspace_ai_settings;
CREATE POLICY manage_ai ON workspace_ai_settings TO umnia_business USING (app.can_manage_ai(workspace_id))
    WITH CHECK (app.can_manage_ai(workspace_id));
INSERT INTO schema_migrations(version) VALUES ('031_ai_settings') ON CONFLICT DO NOTHING;
