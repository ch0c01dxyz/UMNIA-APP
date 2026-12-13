-- An exchange connects two immutable agreed prices. The replacement draft
-- becomes collectible only for the upgrade; a downgrade credits the customer.
CREATE TABLE IF NOT EXISTS rental_exchanges (
    workspace_id uuid NOT NULL,
    original_draft uuid NOT NULL,
    replacement_draft uuid NOT NULL,
    replacement_hold uuid NOT NULL,
    recorded_by uuid NOT NULL REFERENCES identity_subjects(id),
    recorded_at timestamptz NOT NULL,
    PRIMARY KEY (workspace_id, original_draft),
    UNIQUE (workspace_id, replacement_draft),
    CHECK (original_draft <> replacement_draft),
    FOREIGN KEY (workspace_id,original_draft) REFERENCES rental_custody(workspace_id,rental_contract_id),
    FOREIGN KEY (workspace_id,replacement_draft) REFERENCES rental_custody(workspace_id,rental_contract_id),
    FOREIGN KEY (workspace_id,replacement_hold) REFERENCES rental_holds(workspace_id,id)
);
ALTER TABLE rental_exchanges ENABLE ROW LEVEL SECURITY;
ALTER TABLE rental_exchanges FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS exchange_read ON rental_exchanges;
CREATE POLICY exchange_read ON rental_exchanges FOR SELECT TO umnia_business
    USING (app.component_permission(workspace_id,'view_workspace'));
DROP POLICY IF EXISTS exchange_write ON rental_exchanges;
CREATE POLICY exchange_write ON rental_exchanges FOR INSERT TO umnia_business
    WITH CHECK (app.can_manage_rental_settings(workspace_id)
        AND recorded_by=nullif(current_setting('app.current_subject_id',true),'')::uuid);
GRANT SELECT, INSERT(workspace_id,original_draft,replacement_draft,replacement_hold) ON rental_exchanges TO umnia_business;

CREATE OR REPLACE FUNCTION app.exchange_options(ws uuid, original uuid, as_of timestamptz)
RETURNS TABLE (draft uuid, fact uuid, hold uuid, asset uuid, item_name text, serial text, old_price bigint, new_price bigint, currency text)
LANGUAGE sql STABLE SECURITY INVOKER SET search_path=pg_catalog,public,pg_temp AS $$
    SELECT n.rental_contract_id,n.id,h.id,a.id,i.name,a.serial,o.total_minor,n.total_minor,n.currency
    FROM rental_agreed_prices o
    JOIN rental_custody src ON src.workspace_id=o.workspace_id AND src.rental_agreed_price_id=o.id
    JOIN rental_agreed_prices n ON n.workspace_id=o.workspace_id AND n.customer_id=o.customer_id AND n.currency=o.currency
        AND n.starts_at=o.starts_at AND n.ends_at=o.ends_at AND n.rental_contract_id<>o.rental_contract_id
    JOIN rental_holds h ON h.workspace_id=ws AND h.draft_id=n.rental_contract_id AND h.status='held' AND h.expires_at>as_of
    JOIN physical_assets a ON a.workspace_id=ws AND a.id=h.asset_id AND a.catalog_item_id=n.catalog_item_id AND a.condition='ready'
    JOIN catalog_items i ON i.workspace_id=ws AND i.id=a.catalog_item_id AND i.status='active'
    WHERE ws=o.workspace_id AND original=o.rental_contract_id AND src.status='out' AND src.asset_id<>a.id
        AND as_of>=o.starts_at AND as_of<o.ends_at AND app.can_manage_rental_settings(ws)
        AND EXISTS (SELECT 1 FROM module_installations mi JOIN module_entitlements me USING(workspace_id,module_id,version)
                    WHERE mi.workspace_id=ws AND mi.module_id='finance.basic' AND mi.status='active')
        AND NOT EXISTS (SELECT 1 FROM rental_custody c WHERE c.workspace_id=ws AND (c.rental_contract_id=n.rental_contract_id OR (c.asset_id=a.id AND c.status='out')))
        AND NOT EXISTS (SELECT 1 FROM rental_payment_proposals p WHERE p.workspace_id=ws AND p.rental_contract_id=n.rental_contract_id)
        AND NOT EXISTS (SELECT 1 FROM rental_component_receipts r WHERE r.workspace_id=ws AND r.rental_contract_id=original)
$$;
REVOKE ALL ON FUNCTION app.exchange_options(uuid,uuid,timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.exchange_options(uuid,uuid,timestamptz) TO umnia_business;

CREATE OR REPLACE FUNCTION app.apply_rental_exchange() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER SET search_path=pg_catalog,public,pg_temp AS $$
DECLARE selected record; actor uuid; moment timestamptz; request_key text; codes text[];
BEGIN
    PERFORM app.lock_component_workspace(NEW.workspace_id);
    actor := nullif(current_setting('app.current_subject_id',true),'')::uuid;
    moment := clock_timestamp();
    SELECT * INTO selected FROM app.exchange_options(NEW.workspace_id,NEW.original_draft,moment)
        WHERE draft=NEW.replacement_draft AND hold=NEW.replacement_hold;
    IF NOT FOUND THEN RAISE EXCEPTION 'exchange unavailable' USING ERRCODE='P0001'; END IF;
    request_key := 'exchange-'||gen_random_uuid();
    SELECT array_agg(entry->>'code' ORDER BY entry->>'code') INTO codes
        FROM rental_custody_sets s JOIN asset_component_rosters r
          ON r.workspace_id=s.workspace_id AND r.asset_id=s.asset_id AND r.revision=s.roster_revision
        CROSS JOIN LATERAL jsonb_array_elements(r.items) entry
        WHERE s.workspace_id=NEW.workspace_id AND s.rental_contract_id=NEW.original_draft;
    IF codes IS NOT NULL THEN
        INSERT INTO rental_component_receipts(workspace_id,rental_contract_id,client_request_id,item_codes,method,outcome,recorded_by,resolved_at,received_at,effective_date)
            VALUES(NEW.workspace_id,NEW.original_draft,request_key,codes,'pickup','returned',actor,moment,moment,(moment AT TIME ZONE 'Asia/Jakarta')::date);
    END IF;
    UPDATE rental_custody SET status='returned',returned_at=moment,resolved_at=moment,returned_by=actor,resolved_by=actor,
        return_client_request_id=request_key WHERE workspace_id=NEW.workspace_id AND rental_contract_id=NEW.original_draft AND status='out';
    IF NOT FOUND THEN RAISE EXCEPTION 'original custody changed'; END IF;
    INSERT INTO rental_custody(id,workspace_id,rental_contract_id,rental_agreed_price_id,asset_id,hold_id,client_request_id,status,handed_out_at,handed_out_by)
        VALUES(gen_random_uuid(),NEW.workspace_id,NEW.replacement_draft,selected.fact,selected.asset,selected.hold,request_key,'out',moment,actor);
    UPDATE rental_holds SET status='consumed',updated_at=moment WHERE workspace_id=NEW.workspace_id AND id=selected.hold AND status='held';
    IF NOT FOUND THEN RAISE EXCEPTION 'replacement hold changed'; END IF;
    NEW.recorded_at := moment;
    NEW.recorded_by := actor;
    RETURN NEW;
END;
$$;
REVOKE ALL ON FUNCTION app.apply_rental_exchange() FROM PUBLIC;
CREATE OR REPLACE TRIGGER apply_rental_exchange BEFORE INSERT ON rental_exchanges
    FOR EACH ROW EXECUTE FUNCTION app.apply_rental_exchange();
CREATE OR REPLACE VIEW rental_exchange_amounts WITH (security_invoker = true) AS
    SELECT x.workspace_id,x.replacement_draft,n.customer_id,n.currency,
        least(o.total_minor,n.total_minor) AS offset_minor,
        greatest(o.total_minor-n.total_minor,0) AS deposit_minor
    FROM rental_exchanges x
    JOIN rental_agreed_prices o ON o.workspace_id=x.workspace_id AND o.rental_contract_id=x.original_draft
    JOIN rental_agreed_prices n ON n.workspace_id=x.workspace_id AND n.rental_contract_id=x.replacement_draft;
GRANT SELECT ON rental_exchange_amounts TO umnia_business;
INSERT INTO schema_migrations(version) VALUES ('024_rental_exchanges') ON CONFLICT DO NOTHING;
