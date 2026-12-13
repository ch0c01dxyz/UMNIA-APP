DO $migration$
BEGIN
    IF EXISTS (SELECT 1 FROM schema_migrations WHERE version='028_price_retirement') THEN RETURN; END IF;
    ALTER TABLE price_versions ADD COLUMN retired_at timestamptz,
        DROP CONSTRAINT price_versions_no_overlap,
        ADD CONSTRAINT price_versions_no_overlap EXCLUDE USING gist
          (workspace_id WITH =, catalog_item_id WITH =, price_list_id WITH =,
           tstzrange(valid_from, valid_to, '[)') WITH &&)
          WHERE (valid_to IS NOT NULL AND retired_at IS NULL);
    CREATE INDEX price_versions_workspace_page ON price_versions(workspace_id, valid_from, id)
        WHERE retired_at IS NULL;

    -- Only the retirement timestamp may change. Keep original amounts and agreed-price references.
    CREATE OR REPLACE FUNCTION app.retire_price(p_workspace uuid, p_item uuid, p_price uuid)
    RETURNS timestamptz LANGUAGE sql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp AS $$
        UPDATE public.price_versions SET retired_at = clock_timestamp()
        WHERE workspace_id = p_workspace AND catalog_item_id = p_item AND id = p_price
          AND retired_at IS NULL
          AND workspace_id = nullif(current_setting('app.current_workspace_id', true),'')::uuid
          AND app.has_permission(p_workspace, nullif(current_setting('app.current_subject_id', true),'')::uuid,'manage_business_data')
        RETURNING retired_at
    $$;
    REVOKE ALL ON FUNCTION app.retire_price(uuid,uuid,uuid) FROM PUBLIC;
    GRANT EXECUTE ON FUNCTION app.retire_price(uuid,uuid,uuid) TO umnia_business;
    INSERT INTO schema_migrations(version) VALUES ('028_price_retirement');
END
$migration$;
