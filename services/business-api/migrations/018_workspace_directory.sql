-- A signed-in account can discover its memberships before selecting a tenant.
-- The caller proves session possession without supplying a subject or workspace ID.
CREATE INDEX IF NOT EXISTS workspace_memberships_active_subject_idx
    ON public.workspace_memberships (subject_id, workspace_id) WHERE status = 'active';

CREATE OR REPLACE FUNCTION app.session_workspaces(p_token_hash text)
RETURNS TABLE (id uuid, name text)
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
    SELECT w.id, w.name
    FROM public.sessions AS s
    JOIN public.workspace_memberships AS m ON m.subject_id = s.subject_id
    JOIN public.workspaces AS w ON w.id = m.workspace_id
    WHERE s.token_hash = p_token_hash AND s.expires_at > now() AND m.status = 'active';
$$;
REVOKE ALL ON FUNCTION app.session_workspaces(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.session_workspaces(text) TO umnia_business;

INSERT INTO public.schema_migrations (version) VALUES ('018_workspace_directory') ON CONFLICT DO NOTHING;
