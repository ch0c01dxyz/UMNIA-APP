-- Append-only contact log. Each revision carries the full agreed schedule.
CREATE TABLE IF NOT EXISTS rental_collections (
    workspace_id uuid NOT NULL,
    rental_contract_id uuid NOT NULL,
    revision integer NOT NULL CHECK (revision>0),
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    recorded_by uuid NOT NULL REFERENCES identity_subjects(id),
    note text NOT NULL CHECK (length(btrim(note)) BETWEEN 1 AND 500),
    follow_up date,
    promised_on date,
    PRIMARY KEY (workspace_id,rental_contract_id,revision),
    FOREIGN KEY (workspace_id,rental_contract_id) REFERENCES rental_contracts(workspace_id,id)
);
ALTER TABLE rental_collections ENABLE ROW LEVEL SECURITY;
ALTER TABLE rental_collections FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS collection_read ON rental_collections;
CREATE POLICY collection_read ON rental_collections FOR SELECT TO umnia_business
    USING (app.can_assess_damage(workspace_id));
DROP POLICY IF EXISTS collection_append ON rental_collections;
CREATE POLICY collection_append ON rental_collections FOR INSERT TO umnia_business
    WITH CHECK (app.can_assess_damage(workspace_id)
        AND recorded_by=nullif(current_setting('app.current_subject_id',true),'')::uuid);
DROP POLICY IF EXISTS collection_finance ON rental_collections;
CREATE POLICY collection_finance ON rental_collections AS RESTRICTIVE TO umnia_business
    USING (EXISTS (SELECT FROM module_installations i JOIN module_entitlements e USING (workspace_id,module_id,version)
        WHERE i.workspace_id=rental_collections.workspace_id AND i.module_id='finance.basic'
          AND i.status='active' AND i.version='0.1.0'));
REVOKE INSERT ON rental_collections FROM umnia_business;
GRANT SELECT,INSERT(workspace_id,rental_contract_id,revision,recorded_by,note,follow_up,promised_on)
    ON rental_collections TO umnia_business;
GRANT SELECT,INSERT ON rental_collections TO umnia_workspace_archive;
DROP POLICY IF EXISTS archive_owner ON rental_collections;
CREATE POLICY archive_owner ON rental_collections TO umnia_workspace_archive
    USING (app.is_workspace_owner(workspace_id)) WITH CHECK (app.is_workspace_owner(workspace_id));
UPDATE module_registry SET manifest=jsonb_set(manifest,'{backup,tables}',
    (manifest#>'{backup,tables}') || '["rental_collections"]'::jsonb)
    WHERE module_id='rental.basic' AND version='0.1.0' AND NOT (manifest#>'{backup,tables}') ? 'rental_collections';
DO $$
BEGIN
    IF to_regprocedure('umnia_management.check_write()') IS NOT NULL THEN
        CREATE OR REPLACE TRIGGER management_write BEFORE INSERT OR UPDATE OR DELETE ON rental_collections
            FOR EACH ROW WHEN (current_user IN ('umnia_business','umnia_workspace_archive'))
            EXECUTE FUNCTION umnia_management.check_write('rental.basic');
    END IF;
END $$;
INSERT INTO schema_migrations(version) VALUES ('040_rental_collections') ON CONFLICT DO NOTHING;
