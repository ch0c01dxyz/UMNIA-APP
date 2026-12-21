-- Both Finance editions use the same cash, rental and deposit records.
CREATE OR REPLACE FUNCTION app.finance_enabled(ws uuid) RETURNS boolean
LANGUAGE sql STABLE SECURITY INVOKER SET search_path=pg_catalog,public,pg_temp AS $$
    SELECT EXISTS (SELECT FROM module_installations JOIN module_entitlements USING(workspace_id,module_id,version)
        JOIN module_registry USING(module_id,version) WHERE workspace_id=ws AND module_id IN ('finance.basic','finance.advanced')
        AND status='active' AND version='0.1.0')
$$;
REVOKE ALL ON FUNCTION app.finance_enabled(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.finance_enabled(uuid) TO umnia_business;

CREATE OR REPLACE FUNCTION app.can_adjust_deposit(ws uuid) RETURNS boolean
LANGUAGE sql STABLE SECURITY INVOKER SET search_path=pg_catalog,public,pg_temp AS $$
    SELECT app.component_permission(ws,'manage_business_data') AND app.component_permission(ws,'view_workspace')
       AND EXISTS (SELECT FROM workspaces WHERE id=ws AND owner_subject_id=nullif(current_setting('app.current_subject_id',true),'')::uuid)
       AND app.finance_enabled(ws)
$$;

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
        AND app.finance_enabled(ws)
        AND NOT EXISTS (SELECT 1 FROM rental_custody c WHERE c.workspace_id=ws AND (c.rental_contract_id=n.rental_contract_id OR (c.asset_id=a.id AND c.status='out')))
        AND NOT EXISTS (SELECT 1 FROM rental_payment_proposals p WHERE p.workspace_id=ws AND p.rental_contract_id=n.rental_contract_id)
        AND NOT EXISTS (SELECT 1 FROM rental_component_receipts r WHERE r.workspace_id=ws AND r.rental_contract_id=original)
$$;

ALTER POLICY evidence_finance ON correction_evidence USING (app.finance_enabled(workspace_id));
ALTER POLICY collection_finance ON rental_collections USING (app.finance_enabled(workspace_id));
INSERT INTO schema_migrations(version) VALUES ('046_finance_editions') ON CONFLICT DO NOTHING;
