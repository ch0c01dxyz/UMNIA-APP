-- One immutable image per reversal request. The recovery copy travels with
-- existing signed module archives and encrypted PostgreSQL dumps. It also
-- makes a failed object publication retryable without changing the payment.
CREATE TABLE IF NOT EXISTS correction_evidence (
    workspace_id uuid NOT NULL,
    proposal_id uuid NOT NULL,
    object_id uuid NOT NULL DEFAULT gen_random_uuid(),
    recorded_by uuid NOT NULL REFERENCES identity_subjects(id),
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    recovery_png text NOT NULL CHECK (octet_length(recovery_png) BETWEEN 1 AND 174764),
    sha256 text NOT NULL CHECK (sha256 = encode(sha256(decode(recovery_png,'base64')),'hex')),
    PRIMARY KEY (workspace_id,proposal_id),
    UNIQUE (workspace_id,object_id),
    FOREIGN KEY (workspace_id,proposal_id) REFERENCES rental_payment_reversal_proposals(workspace_id,id)
);
ALTER TABLE correction_evidence ENABLE ROW LEVEL SECURITY;
ALTER TABLE correction_evidence FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS evidence_read ON correction_evidence;
CREATE POLICY evidence_read ON correction_evidence FOR SELECT TO umnia_business
    USING (app.component_permission(workspace_id,'manage_business_data') AND app.component_permission(workspace_id,'view_workspace') AND EXISTS (
        SELECT FROM rental_payment_reversal_proposals p WHERE p.workspace_id=correction_evidence.workspace_id
          AND p.id=proposal_id AND (p.proposed_by=nullif(current_setting('app.current_subject_id',true),'')::uuid
            OR app.is_workspace_owner(p.workspace_id))));
DROP POLICY IF EXISTS evidence_post ON correction_evidence;
CREATE POLICY evidence_post ON correction_evidence FOR INSERT TO umnia_business
    WITH CHECK (app.component_permission(workspace_id,'manage_business_data') AND app.component_permission(workspace_id,'view_workspace')
        AND recorded_by=nullif(current_setting('app.current_subject_id',true),'')::uuid
        AND EXISTS (SELECT FROM rental_payment_reversal_proposals p WHERE p.workspace_id=correction_evidence.workspace_id
          AND p.id=proposal_id AND p.proposed_by=recorded_by
          AND NOT EXISTS (SELECT FROM rental_payment_reversals r WHERE r.workspace_id=p.workspace_id AND r.payment_id=p.payment_id)));
DROP POLICY IF EXISTS evidence_finance ON correction_evidence;
CREATE POLICY evidence_finance ON correction_evidence AS RESTRICTIVE TO umnia_business
    USING (EXISTS (SELECT FROM module_installations i JOIN module_entitlements e USING (workspace_id,module_id,version)
        WHERE i.workspace_id=correction_evidence.workspace_id AND i.module_id='finance.basic'
          AND i.status='active' AND i.version='0.1.0'));
GRANT SELECT, INSERT(workspace_id,proposal_id,recorded_by,recovery_png,sha256) ON correction_evidence TO umnia_business;
GRANT SELECT, INSERT ON correction_evidence TO umnia_workspace_archive;
DROP POLICY IF EXISTS archive_owner ON correction_evidence;
CREATE POLICY archive_owner ON correction_evidence TO umnia_workspace_archive
    USING (app.is_workspace_owner(workspace_id)) WITH CHECK (app.is_workspace_owner(workspace_id));
UPDATE module_registry SET manifest=jsonb_set(manifest,'{backup,tables}',
    (manifest#>'{backup,tables}') || '["correction_evidence"]'::jsonb)
    WHERE module_id='finance.basic' AND version='0.1.0' AND NOT (manifest#>'{backup,tables}') ? 'correction_evidence';
DO $$
BEGIN
    IF to_regprocedure('umnia_management.check_write()') IS NOT NULL THEN
        CREATE OR REPLACE TRIGGER management_write BEFORE INSERT OR UPDATE OR DELETE ON correction_evidence
            FOR EACH ROW WHEN (current_user IN ('umnia_business','umnia_workspace_archive'))
            EXECUTE FUNCTION umnia_management.check_write('finance.basic');
    END IF;
END $$;
INSERT INTO schema_migrations(version) VALUES ('043_correction_evidence') ON CONFLICT DO NOTHING;
