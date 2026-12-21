-- Deferred receipt validation runs as the archive login under owner RLS.
GRANT EXECUTE ON FUNCTION app.component_set_status(uuid,uuid) TO umnia_workspace_archive;
INSERT INTO schema_migrations(version) VALUES ('045_archive_component_check') ON CONFLICT DO NOTHING;
