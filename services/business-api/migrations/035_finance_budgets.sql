ALTER TABLE finance_expenses ADD COLUMN IF NOT EXISTS category text NOT NULL DEFAULT ''
    CHECK (category='' OR (kind='expense' AND reverses_id IS NULL AND category IN
        ('supplies','transport','utilities','maintenance','rent','wages','marketing','other')));
GRANT INSERT(category) ON finance_expenses TO umnia_business;

CREATE TABLE IF NOT EXISTS finance_budgets (
    workspace_id uuid NOT NULL REFERENCES workspaces(id),
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    request_key uuid NOT NULL,
    recorded_by uuid NOT NULL REFERENCES identity_subjects(id),
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    period date NOT NULL CHECK (extract(day FROM period)=1),
    revision integer NOT NULL CHECK (revision>0),
    amount_minor bigint NOT NULL CHECK (amount_minor>=0),
    PRIMARY KEY (workspace_id,id),
    UNIQUE(workspace_id,request_key),
    UNIQUE(workspace_id,period,revision)
);
ALTER TABLE finance_budgets ENABLE ROW LEVEL SECURITY;
ALTER TABLE finance_budgets FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS expense_owner ON finance_budgets;
CREATE POLICY expense_owner ON finance_budgets FOR SELECT TO umnia_business
    USING (app.can_adjust_deposit(workspace_id));
DROP POLICY IF EXISTS expense_post ON finance_budgets;
CREATE POLICY expense_post ON finance_budgets FOR INSERT TO umnia_business
    WITH CHECK (app.can_adjust_deposit(workspace_id) AND recorded_by=nullif(current_setting('app.current_subject_id',true),'')::uuid);
GRANT SELECT, INSERT(workspace_id,request_key,recorded_by,period,revision,amount_minor) ON finance_budgets TO umnia_business;
GRANT SELECT, INSERT ON finance_budgets TO umnia_workspace_archive;
DROP POLICY IF EXISTS archive_owner ON finance_budgets;
CREATE POLICY archive_owner ON finance_budgets TO umnia_workspace_archive
    USING (app.is_workspace_owner(workspace_id)) WITH CHECK (app.is_workspace_owner(workspace_id));
UPDATE module_registry SET manifest=jsonb_set(manifest,'{backup,tables}',
    '["rental_payment_proposals","rental_payments","rental_payment_reversal_proposals","rental_payment_reversals","customer_deposit_adjustments","finance_expenses","finance_budgets"]'::jsonb)
    WHERE module_id='finance.basic' AND version='0.1.0';
DO $$
BEGIN
    IF to_regprocedure('umnia_management.check_write()') IS NOT NULL THEN
        CREATE OR REPLACE TRIGGER management_write BEFORE INSERT OR UPDATE OR DELETE ON finance_budgets
            FOR EACH ROW WHEN (current_user IN ('umnia_business','umnia_workspace_archive'))
            EXECUTE FUNCTION umnia_management.check_write('finance.basic');
    END IF;
END $$;
INSERT INTO schema_migrations(version) VALUES ('035_finance_budgets') ON CONFLICT DO NOTHING;
