-- The tenant equality remains per row. Membership and role checks are
-- constant within a statement, so let PostgreSQL evaluate them as InitPlans.
ALTER POLICY parties_select ON parties USING (
    workspace_id = nullif(current_setting('app.current_workspace_id',true),'')::uuid
    AND (SELECT app.is_member(nullif(current_setting('app.current_workspace_id',true),'')::uuid,
                              nullif(current_setting('app.current_subject_id',true),'')::uuid))
    AND (SELECT app.component_permission(nullif(current_setting('app.current_workspace_id',true),'')::uuid,'view_workspace'))
);

-- Preserve the original policy for inserts and updates. Restrict its commands
-- so it cannot also cause a per-row permission check during SELECT.
DROP POLICY IF EXISTS contact_manager ON customer_contacts;
DROP POLICY IF EXISTS contact_read ON customer_contacts;
CREATE POLICY contact_read ON customer_contacts FOR SELECT TO umnia_business USING (
    workspace_id = nullif(current_setting('app.current_workspace_id',true),'')::uuid
    AND (SELECT app.component_permission(nullif(current_setting('app.current_workspace_id',true),'')::uuid,'view_workspace')
            AND app.component_permission(nullif(current_setting('app.current_workspace_id',true),'')::uuid,'manage_business_data'))
);
DROP POLICY IF EXISTS contact_create ON customer_contacts;
CREATE POLICY contact_create ON customer_contacts FOR INSERT TO umnia_business
    WITH CHECK (app.component_permission(workspace_id,'view_workspace')
            AND app.component_permission(workspace_id,'manage_business_data'));
DROP POLICY IF EXISTS contact_edit ON customer_contacts;
CREATE POLICY contact_edit ON customer_contacts FOR UPDATE TO umnia_business
    USING (app.component_permission(workspace_id,'view_workspace')
       AND app.component_permission(workspace_id,'manage_business_data'));

INSERT INTO schema_migrations(version) VALUES ('042_directory_reads') ON CONFLICT DO NOTHING;
