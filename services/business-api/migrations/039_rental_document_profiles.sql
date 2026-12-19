-- One current profile per business. Restore conflicts never replace a newer profile.
CREATE TABLE IF NOT EXISTS rental_document_profiles (
    workspace_id uuid PRIMARY KEY REFERENCES workspaces(id),
    revision uuid NOT NULL DEFAULT gen_random_uuid(),
    address text NOT NULL CHECK (length(address)<=300),
    whatsapp text NOT NULL CHECK (whatsapp='' OR whatsapp ~ '^[+]?[0-9]{8,15}$'),
    bank text NOT NULL CHECK (length(bank)<=80),
    account text NOT NULL CHECK (account='' OR account ~ '^[0-9]{4,34}$'),
    holder text NOT NULL CHECK (length(holder)<=120),
    note text NOT NULL CHECK (length(note)<=500),
    signer text NOT NULL CHECK (length(signer)<=100),
    logo text NOT NULL CHECK (length(logo)<=174764),
    signature text NOT NULL CHECK (length(signature)<=174764),
    CHECK ((bank='' AND account='' AND holder='') OR (bank<>'' AND account<>'' AND holder<>'')),
    CHECK (signature='' OR signer<>'')
);
ALTER TABLE rental_document_profiles ENABLE ROW LEVEL SECURITY;
ALTER TABLE rental_document_profiles FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS profile_read ON rental_document_profiles;
CREATE POLICY profile_read ON rental_document_profiles FOR SELECT TO umnia_business
    USING (app.can_assess_damage(workspace_id));
DROP POLICY IF EXISTS profile_owner ON rental_document_profiles;
CREATE POLICY profile_owner ON rental_document_profiles TO umnia_business
    USING (app.can_manage_rental_settings(workspace_id))
    WITH CHECK (app.can_manage_rental_settings(workspace_id));
GRANT SELECT,INSERT,UPDATE ON rental_document_profiles TO umnia_business;
GRANT SELECT,INSERT ON rental_document_profiles TO umnia_workspace_archive;
DROP POLICY IF EXISTS archive_owner ON rental_document_profiles;
CREATE POLICY archive_owner ON rental_document_profiles TO umnia_workspace_archive
    USING (app.is_workspace_owner(workspace_id)) WITH CHECK (app.is_workspace_owner(workspace_id));
UPDATE module_registry SET manifest=jsonb_set(manifest,'{backup,tables}',
    (manifest#>'{backup,tables}') || '["rental_document_profiles"]'::jsonb)
    WHERE module_id='rental.basic' AND version='0.1.0' AND NOT (manifest#>'{backup,tables}') ? 'rental_document_profiles';
DO $$
BEGIN
    IF to_regprocedure('umnia_management.check_write()') IS NOT NULL THEN
        CREATE OR REPLACE TRIGGER management_write BEFORE INSERT OR UPDATE OR DELETE ON rental_document_profiles
            FOR EACH ROW WHEN (current_user IN ('umnia_business','umnia_workspace_archive'))
            EXECUTE FUNCTION umnia_management.check_write('rental.basic');
    END IF;
END $$;
INSERT INTO schema_migrations(version) VALUES ('039_rental_document_profiles') ON CONFLICT DO NOTHING;
