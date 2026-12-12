CREATE TABLE IF NOT EXISTS rental_damage_assessments (
    workspace_id uuid NOT NULL,
    rental_contract_id uuid NOT NULL,
    amount_minor bigint NOT NULL CHECK (amount_minor BETWEEN 1 AND 2147483647),
    reason text NOT NULL CHECK (length(btrim(reason)) BETWEEN 1 AND 500),
    assessed_by uuid NOT NULL REFERENCES identity_subjects(id),
    assessed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, rental_contract_id),
    FOREIGN KEY (workspace_id, rental_contract_id) REFERENCES rental_custody(workspace_id, rental_contract_id)
);
ALTER TABLE rental_damage_assessments ENABLE ROW LEVEL SECURITY;
ALTER TABLE rental_damage_assessments FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS read_assessment ON rental_damage_assessments;
CREATE POLICY read_assessment ON rental_damage_assessments FOR SELECT TO umnia_business
    USING (app.component_permission(workspace_id,'view_workspace'));
CREATE OR REPLACE FUNCTION app.can_assess_damage(ws uuid) RETURNS boolean
LANGUAGE sql STABLE SECURITY INVOKER SET search_path = pg_catalog, pg_temp AS $$
    SELECT app.component_permission(ws,'manage_business_data') AND app.component_permission(ws,'view_workspace')
       AND EXISTS (SELECT FROM public.module_installations i JOIN public.module_entitlements e USING (workspace_id,module_id,version)
                   WHERE i.workspace_id=ws AND i.module_id='rental.basic' AND i.status='active')
$$;
REVOKE ALL ON FUNCTION app.can_assess_damage(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.can_assess_damage(uuid) TO umnia_business;
DROP POLICY IF EXISTS assess_damage ON rental_damage_assessments;
CREATE POLICY assess_damage ON rental_damage_assessments FOR INSERT TO umnia_business WITH CHECK (
    app.can_assess_damage(workspace_id)
    AND assessed_by = nullif(current_setting('app.current_subject_id',true),'')::uuid
    AND EXISTS (SELECT 1 FROM rental_custody c JOIN rental_agreed_prices f ON f.id=c.rental_agreed_price_id AND f.workspace_id=c.workspace_id
        WHERE c.workspace_id=rental_damage_assessments.workspace_id AND c.rental_contract_id=rental_damage_assessments.rental_contract_id
          AND f.currency='IDR' AND f.total_minor <= 9223372036854775807-rental_damage_assessments.amount_minor
          AND (c.status='damaged' OR (c.status='lost' AND EXISTS (
            SELECT 1 FROM rental_component_receipts e WHERE e.workspace_id=c.workspace_id AND e.rental_contract_id=c.rental_contract_id AND e.outcome='damaged'))))
);
GRANT SELECT, INSERT (workspace_id,rental_contract_id,amount_minor,reason,assessed_by) ON rental_damage_assessments TO umnia_business;
INSERT INTO schema_migrations(version) VALUES ('023_damage_assessments') ON CONFLICT DO NOTHING;
