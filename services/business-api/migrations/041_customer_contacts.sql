-- Keep optional contact data out of generic party reads.
CREATE TABLE IF NOT EXISTS customer_contacts (
    workspace_id uuid NOT NULL,
    customer_id uuid NOT NULL,
    revision uuid NOT NULL DEFAULT gen_random_uuid(),
    whatsapp text NOT NULL CHECK (whatsapp='' OR whatsapp ~ '^[+]?[0-9]{8,15}$'),
    email text NOT NULL CHECK (length(email)<=254),
    address text NOT NULL CHECK (length(address)<=500),
    PRIMARY KEY(workspace_id,customer_id),
    FOREIGN KEY(workspace_id,customer_id) REFERENCES parties(workspace_id,id) ON DELETE CASCADE
);
ALTER TABLE customer_contacts ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_contacts FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS contact_manager ON customer_contacts;
CREATE POLICY contact_manager ON customer_contacts TO umnia_business
    USING (app.component_permission(workspace_id,'view_workspace')
       AND app.component_permission(workspace_id,'manage_business_data'));
GRANT SELECT, INSERT(workspace_id,customer_id,whatsapp,email,address),
    UPDATE(whatsapp,email,address,revision) ON customer_contacts TO umnia_business;
GRANT SELECT,INSERT ON customer_contacts TO umnia_workspace_archive;
DROP POLICY IF EXISTS archive_owner ON customer_contacts;
CREATE POLICY archive_owner ON customer_contacts TO umnia_workspace_archive
    USING (app.is_workspace_owner(workspace_id)) WITH CHECK (app.is_workspace_owner(workspace_id));
CREATE INDEX IF NOT EXISTS rental_customer_contracts ON rental_contracts(workspace_id,customer_id,created_at DESC,id);
INSERT INTO schema_migrations(version) VALUES ('041_customer_contacts') ON CONFLICT DO NOTHING;
