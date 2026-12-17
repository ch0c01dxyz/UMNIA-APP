CREATE TABLE IF NOT EXISTS finance_expenses (
    workspace_id uuid NOT NULL REFERENCES workspaces(id),
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    request_key uuid NOT NULL,
    recorded_by uuid NOT NULL REFERENCES identity_subjects(id),
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    reason text NOT NULL CHECK (reason ~ '\S' AND char_length(reason)<=300),
    amount_minor bigint CHECK (amount_minor>0),
    reverses_id uuid,
    PRIMARY KEY (workspace_id,id),
    UNIQUE (workspace_id,request_key),
    UNIQUE (workspace_id,reverses_id),
    FOREIGN KEY (workspace_id,reverses_id) REFERENCES finance_expenses(workspace_id,id),
    CHECK ((amount_minor IS NULL) = (reverses_id IS NOT NULL) AND id IS DISTINCT FROM reverses_id)
);
ALTER TABLE finance_expenses ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT 'expense' CHECK(kind IN ('expense','capital','borrow','repay','lend','collect'));
ALTER TABLE finance_expenses ADD COLUMN IF NOT EXISTS approved_balance numeric CHECK(approved_balance<0);
CREATE INDEX IF NOT EXISTS finance_expenses_history ON finance_expenses(workspace_id,recorded_at DESC,id DESC);
ALTER TABLE finance_expenses ENABLE ROW LEVEL SECURITY;
ALTER TABLE finance_expenses FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS expense_owner ON finance_expenses;
CREATE POLICY expense_owner ON finance_expenses FOR SELECT TO umnia_business
    USING (app.can_adjust_deposit(workspace_id));
DROP POLICY IF EXISTS expense_post ON finance_expenses;
CREATE POLICY expense_post ON finance_expenses FOR INSERT TO umnia_business
    WITH CHECK (app.can_adjust_deposit(workspace_id) AND recorded_by=nullif(current_setting('app.current_subject_id',true),'')::uuid);
GRANT SELECT, INSERT(workspace_id,request_key,recorded_by,reason,amount_minor,reverses_id,kind,approved_balance) ON finance_expenses TO umnia_business;
GRANT SELECT, INSERT ON finance_expenses TO umnia_workspace_archive;
DROP POLICY IF EXISTS archive_owner ON finance_expenses;
CREATE POLICY archive_owner ON finance_expenses TO umnia_workspace_archive
    USING (app.is_workspace_owner(workspace_id)) WITH CHECK (app.is_workspace_owner(workspace_id));
UPDATE module_registry SET manifest=jsonb_set(manifest,'{backup,tables}',
    '["rental_payment_proposals","rental_payments","rental_payment_reversal_proposals","rental_payment_reversals","customer_deposit_adjustments","finance_expenses"]'::jsonb)
    WHERE module_id='finance.basic' AND version='0.1.0';
CREATE OR REPLACE FUNCTION app.validate_expense_correction() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    IF NEW.reverses_id IS NOT NULL AND NOT EXISTS (
        SELECT FROM public.finance_expenses e WHERE e.workspace_id=NEW.workspace_id
        AND e.id=NEW.reverses_id AND e.amount_minor IS NOT NULL AND e.kind=NEW.kind AND e.recorded_at<=NEW.recorded_at
    ) THEN
        RAISE EXCEPTION 'Invalid expense correction' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER expense_correction BEFORE INSERT ON finance_expenses
    FOR EACH ROW EXECUTE FUNCTION app.validate_expense_correction();
DO $$
BEGIN
    IF to_regprocedure('umnia_management.check_write()') IS NOT NULL THEN
        CREATE OR REPLACE TRIGGER management_write BEFORE INSERT OR UPDATE OR DELETE ON finance_expenses
            FOR EACH ROW WHEN (current_user IN ('umnia_business','umnia_workspace_archive'))
            EXECUTE FUNCTION umnia_management.check_write('finance.basic');
    END IF;
END $$;
INSERT INTO schema_migrations(version) VALUES ('032_finance_expenses') ON CONFLICT DO NOTHING;
