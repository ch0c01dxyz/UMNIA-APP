-- Existing entries share an unnamed balance. No assignment based on free-form notes.
ALTER TABLE finance_expenses ADD COLUMN IF NOT EXISTS party text NOT NULL DEFAULT ''
    CHECK (char_length(party)<=100 AND (party='' OR kind IN ('borrow','repay','lend','collect')));
GRANT INSERT(party) ON finance_expenses TO umnia_business;
CREATE OR REPLACE FUNCTION app.validate_expense_correction() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    IF NEW.reverses_id IS NOT NULL AND NOT EXISTS (
        SELECT FROM public.finance_expenses e WHERE e.workspace_id=NEW.workspace_id
        AND e.party=NEW.party AND e.id=NEW.reverses_id AND e.amount_minor IS NOT NULL AND e.kind=NEW.kind AND e.recorded_at<=NEW.recorded_at
    ) THEN
        RAISE EXCEPTION 'Invalid expense correction' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;
INSERT INTO schema_migrations(version) VALUES ('033_finance_parties') ON CONFLICT DO NOTHING;
