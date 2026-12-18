-- Settlements are appended under the same workspace lock as payments.
CREATE TABLE IF NOT EXISTS rental_loss_proposals (
    workspace_id uuid NOT NULL,
    rental_contract_id uuid NOT NULL,
    proposal_id uuid NOT NULL DEFAULT gen_random_uuid(),
    amount_minor bigint NOT NULL CHECK(amount_minor BETWEEN 1 AND 2147483647),
    reason text NOT NULL CHECK(length(btrim(reason)) BETWEEN 1 AND 500),
    recorded_by uuid NOT NULL REFERENCES identity_subjects(id),
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(workspace_id,rental_contract_id,proposal_id),
    FOREIGN KEY(workspace_id,rental_contract_id) REFERENCES rental_custody(workspace_id,rental_contract_id)
);
CREATE TABLE IF NOT EXISTS rental_loss_decisions (
    workspace_id uuid NOT NULL,
    rental_contract_id uuid NOT NULL,
    proposal_id uuid NOT NULL,
    approved boolean NOT NULL,
    recorded_by uuid NOT NULL REFERENCES identity_subjects(id),
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(workspace_id,rental_contract_id,proposal_id),
    FOREIGN KEY(workspace_id,rental_contract_id,proposal_id) REFERENCES rental_loss_proposals
);
CREATE UNIQUE INDEX IF NOT EXISTS one_loss_charge ON rental_loss_decisions(workspace_id,rental_contract_id) WHERE approved;

CREATE TABLE IF NOT EXISTS rental_bill_credits (
    workspace_id uuid NOT NULL,
    rental_contract_id uuid NOT NULL,
    source_draft uuid NOT NULL,
    kind text NOT NULL CHECK(kind='exchange' OR (kind='found' AND source_draft=rental_contract_id)),
    reduction_minor bigint NOT NULL CHECK(reduction_minor>0),
    deposit_minor bigint NOT NULL CHECK(deposit_minor BETWEEN 0 AND reduction_minor),
    recorded_by uuid NOT NULL REFERENCES identity_subjects(id),
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(workspace_id,source_draft,kind,rental_contract_id),
    FOREIGN KEY(workspace_id,rental_contract_id) REFERENCES rental_custody(workspace_id,rental_contract_id),
    FOREIGN KEY(workspace_id,source_draft) REFERENCES rental_custody(workspace_id,rental_contract_id)
);

ALTER TABLE rental_loss_proposals ENABLE ROW LEVEL SECURITY;
ALTER TABLE rental_loss_proposals FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS settlement_read ON rental_loss_proposals;
CREATE POLICY settlement_read ON rental_loss_proposals FOR SELECT TO umnia_business
    USING (app.component_permission(workspace_id,'view_workspace'));
DROP POLICY IF EXISTS settlement_insert ON rental_loss_proposals;
CREATE POLICY settlement_insert ON rental_loss_proposals FOR INSERT TO umnia_business WITH CHECK (
    recorded_by=nullif(current_setting('app.current_subject_id',true),'')::uuid AND app.can_assess_damage(workspace_id)
    AND EXISTS (SELECT FROM rental_custody c JOIN rental_agreed_prices f USING(workspace_id,rental_contract_id)
        WHERE c.workspace_id=rental_loss_proposals.workspace_id AND c.rental_contract_id=rental_loss_proposals.rental_contract_id
          AND c.status='lost' AND f.currency='IDR'
          AND NOT EXISTS(SELECT FROM asset_recoveries a WHERE a.workspace_id=c.workspace_id AND a.rental_contract_id=c.rental_contract_id)));
GRANT SELECT,INSERT(workspace_id,rental_contract_id,amount_minor,reason,recorded_by) ON rental_loss_proposals TO umnia_business;
GRANT SELECT,INSERT ON rental_loss_proposals TO umnia_workspace_archive;
DROP POLICY IF EXISTS archive_owner ON rental_loss_proposals;
CREATE POLICY archive_owner ON rental_loss_proposals TO umnia_workspace_archive
    USING (app.is_workspace_owner(workspace_id)) WITH CHECK (app.is_workspace_owner(workspace_id));

ALTER TABLE rental_loss_decisions ENABLE ROW LEVEL SECURITY;
ALTER TABLE rental_loss_decisions FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS settlement_read ON rental_loss_decisions;
CREATE POLICY settlement_read ON rental_loss_decisions FOR SELECT TO umnia_business
    USING (app.component_permission(workspace_id,'view_workspace'));
DROP POLICY IF EXISTS settlement_insert ON rental_loss_decisions;
CREATE POLICY settlement_insert ON rental_loss_decisions FOR INSERT TO umnia_business WITH CHECK (
    recorded_by=nullif(current_setting('app.current_subject_id',true),'')::uuid AND app.can_manage_rental_settings(workspace_id) AND app.can_adjust_deposit(workspace_id)
    AND EXISTS (SELECT FROM rental_custody c JOIN rental_agreed_prices f USING(workspace_id,rental_contract_id)
        WHERE c.workspace_id=rental_loss_decisions.workspace_id AND c.rental_contract_id=rental_loss_decisions.rental_contract_id
          AND c.status='lost' AND f.currency='IDR'
          AND NOT EXISTS(SELECT FROM asset_recoveries a WHERE a.workspace_id=c.workspace_id AND a.rental_contract_id=c.rental_contract_id)));
GRANT SELECT,INSERT(workspace_id,rental_contract_id,proposal_id,approved,recorded_by) ON rental_loss_decisions TO umnia_business;
GRANT SELECT,INSERT ON rental_loss_decisions TO umnia_workspace_archive;
DROP POLICY IF EXISTS archive_owner ON rental_loss_decisions;
CREATE POLICY archive_owner ON rental_loss_decisions TO umnia_workspace_archive
    USING (app.is_workspace_owner(workspace_id)) WITH CHECK (app.is_workspace_owner(workspace_id));

ALTER TABLE rental_bill_credits ENABLE ROW LEVEL SECURITY;
ALTER TABLE rental_bill_credits FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS settlement_read ON rental_bill_credits;
CREATE POLICY settlement_read ON rental_bill_credits FOR SELECT TO umnia_business
    USING (app.component_permission(workspace_id,'view_workspace'));
DROP POLICY IF EXISTS settlement_insert ON rental_bill_credits;
CREATE POLICY settlement_insert ON rental_bill_credits FOR INSERT TO umnia_business WITH CHECK (
    recorded_by=nullif(current_setting('app.current_subject_id',true),'')::uuid AND app.can_manage_rental_settings(workspace_id) AND app.can_adjust_deposit(workspace_id)
    AND ((kind='found' AND EXISTS (
        SELECT FROM rental_loss_proposals p JOIN rental_loss_decisions d USING(workspace_id,rental_contract_id,proposal_id)
        WHERE p.workspace_id=rental_bill_credits.workspace_id AND p.rental_contract_id=rental_bill_credits.source_draft
          AND d.approved AND p.amount_minor=rental_bill_credits.reduction_minor))
    OR (kind='exchange' AND EXISTS (
        WITH RECURSIVE chain(id) AS (
            SELECT rental_bill_credits.source_draft UNION
            SELECT x.original_draft FROM rental_exchanges x JOIN chain ON chain.id=x.replacement_draft
            WHERE x.workspace_id=rental_bill_credits.workspace_id)
        SELECT FROM rental_exchanges x JOIN rental_exchange_amounts a USING(workspace_id,replacement_draft)
        WHERE x.workspace_id=rental_bill_credits.workspace_id AND x.original_draft=rental_bill_credits.source_draft
          AND a.deposit_minor>=rental_bill_credits.reduction_minor
          AND rental_bill_credits.rental_contract_id IN (SELECT id FROM chain)))));
GRANT SELECT,INSERT(workspace_id,rental_contract_id,source_draft,kind,reduction_minor,deposit_minor,recorded_by) ON rental_bill_credits TO umnia_business;
GRANT SELECT,INSERT ON rental_bill_credits TO umnia_workspace_archive;
DROP POLICY IF EXISTS archive_owner ON rental_bill_credits;
CREATE POLICY archive_owner ON rental_bill_credits TO umnia_workspace_archive
    USING (app.is_workspace_owner(workspace_id)) WITH CHECK (app.is_workspace_owner(workspace_id));

CREATE OR REPLACE VIEW rental_bill_adjustments WITH (security_invoker=true) AS
    SELECT workspace_id,rental_contract_id,sum(loss) AS loss,sum(reduction) AS reduction,sum(deposit) AS deposit
    FROM (
        SELECT workspace_id,rental_contract_id,amount_minor AS loss,0 AS reduction,0 AS deposit
        FROM rental_loss_proposals JOIN rental_loss_decisions USING(workspace_id,rental_contract_id,proposal_id)
        WHERE approved
        UNION ALL
        SELECT workspace_id,rental_contract_id,0,reduction_minor,deposit_minor FROM rental_bill_credits
    ) a GROUP BY workspace_id,rental_contract_id;
GRANT SELECT ON rental_bill_adjustments TO umnia_business;

-- Preserve historical exchange balances for swaps recorded before this migration.
CREATE OR REPLACE FUNCTION app.customer_deposit_balance(ws uuid, customer uuid, denomination text) RETURNS numeric
LANGUAGE sql STABLE SECURITY INVOKER SET search_path=pg_catalog,public,pg_temp AS $$
    SELECT COALESCE((SELECT sum(p.tendered_minor::numeric-p.amount_minor)
        FROM rental_agreed_prices f JOIN rental_payments p ON p.workspace_id=f.workspace_id AND p.rental_agreed_price_id=f.id
        WHERE f.workspace_id=ws AND f.customer_id=customer AND f.currency=denomination AND p.excess_action='deposit'
          AND NOT EXISTS (SELECT FROM rental_payment_reversals r WHERE r.workspace_id=ws AND r.payment_id=p.id)),0)
       + COALESCE((SELECT sum(deposit_minor) FROM rental_exchange_amounts x
                   WHERE workspace_id=ws AND customer_id=customer AND currency=denomination
                   AND NOT EXISTS (SELECT FROM rental_bill_credits c JOIN rental_exchanges e
                       ON e.workspace_id=c.workspace_id AND e.original_draft=c.source_draft
                       WHERE c.workspace_id=ws AND c.kind='exchange' AND e.replacement_draft=x.replacement_draft)),0)
       + COALESCE((SELECT sum(c.deposit_minor) FROM rental_bill_credits c
                   JOIN rental_agreed_prices f USING(workspace_id,rental_contract_id)
                   WHERE c.workspace_id=ws AND f.customer_id=customer AND f.currency=denomination),0)
       + COALESCE((SELECT sum(delta_minor) FROM customer_deposit_adjustments
                   WHERE workspace_id=ws AND customer_id=customer AND denomination='IDR'),0)
$$;
UPDATE module_registry SET manifest=jsonb_set(manifest,'{backup,tables}',
    (manifest#>'{backup,tables}') || '["rental_loss_proposals", "rental_loss_decisions", "rental_bill_credits"]'::jsonb)
    WHERE module_id='rental.basic' AND version='0.1.0' AND NOT (manifest#>'{backup,tables}') ? 'rental_bill_credits';
DO $$
BEGIN
    IF to_regprocedure('umnia_management.check_write()') IS NOT NULL THEN
        CREATE OR REPLACE TRIGGER management_write BEFORE INSERT OR UPDATE OR DELETE ON rental_loss_proposals
            FOR EACH ROW WHEN (current_user IN ('umnia_business','umnia_workspace_archive'))
            EXECUTE FUNCTION umnia_management.check_write('rental.basic');
    END IF;
END $$;
DO $$
BEGIN
    IF to_regprocedure('umnia_management.check_write()') IS NOT NULL THEN
        CREATE OR REPLACE TRIGGER management_write BEFORE INSERT OR UPDATE OR DELETE ON rental_loss_decisions
            FOR EACH ROW WHEN (current_user IN ('umnia_business','umnia_workspace_archive'))
            EXECUTE FUNCTION umnia_management.check_write('rental.basic');
    END IF;
END $$;
DO $$
BEGIN
    IF to_regprocedure('umnia_management.check_write()') IS NOT NULL THEN
        CREATE OR REPLACE TRIGGER management_write BEFORE INSERT OR UPDATE OR DELETE ON rental_bill_credits
            FOR EACH ROW WHEN (current_user IN ('umnia_business','umnia_workspace_archive'))
            EXECUTE FUNCTION umnia_management.check_write('rental.basic');
    END IF;
END $$;
INSERT INTO schema_migrations(version) VALUES ('037_rental_settlements') ON CONFLICT DO NOTHING;
