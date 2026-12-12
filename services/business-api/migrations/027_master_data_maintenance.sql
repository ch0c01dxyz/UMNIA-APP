DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'umnia_master_editor') THEN
        CREATE ROLE umnia_master_editor NOLOGIN;
    END IF;
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'umnia_master_editor' AND
        (rolcanlogin OR rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb OR rolreplication))
        OR EXISTS (SELECT FROM pg_auth_members WHERE roleid = 'umnia_master_editor'::regrole OR member = 'umnia_master_editor'::regrole) THEN
        RAISE EXCEPTION 'unsafe master editor role';
    END IF;
END $$;
GRANT USAGE ON SCHEMA app, public TO umnia_master_editor;
GRANT EXECUTE ON FUNCTION app.component_permission(uuid,text), app.has_permission(uuid,uuid,text), app.is_member(uuid,uuid) TO umnia_master_editor;
GRANT SELECT, DELETE ON parties, catalog_items TO umnia_master_editor;
GRANT UPDATE(display_name, updated_at) ON parties TO umnia_master_editor;
GRANT UPDATE(sku, name, unit, revision, updated_at) ON catalog_items TO umnia_master_editor;
GRANT INSERT(workspace_id, actor_subject_id, action, entity_type, entity_id) ON audit_events TO umnia_master_editor;
DO $$
DECLARE rel text;
BEGIN
    FOREACH rel IN ARRAY ARRAY['parties','catalog_items'] LOOP
        EXECUTE format('DROP POLICY IF EXISTS master_edit ON %I', rel);
        EXECUTE format('CREATE POLICY master_edit ON %I FOR UPDATE TO umnia_master_editor USING
            (app.component_permission(workspace_id,''manage_business_data''))', rel);
        EXECUTE format('DROP POLICY IF EXISTS master_delete ON %I', rel);
        EXECUTE format('CREATE POLICY master_delete ON %I FOR DELETE TO umnia_master_editor USING
            (app.component_permission(workspace_id,''manage_business_data''))', rel);
    END LOOP;
END $$;

-- Movement quantities retain the unit used when the stock ledger was opened.
CREATE UNIQUE INDEX IF NOT EXISTS catalog_stock_unit_key ON catalog_items(workspace_id,id,unit);
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='inventory_items'::regclass AND conname='stock_catalog_unit') THEN
        ALTER TABLE inventory_items ADD CONSTRAINT stock_catalog_unit FOREIGN KEY(workspace_id,catalog_item_id,unit)
            REFERENCES catalog_items(workspace_id,id,unit);
    END IF;
END $$;

CREATE OR REPLACE FUNCTION app.change_master_record(ws uuid, target uuid, kind text, operation text,
    prior_name text, prior_revision bigint, new_name text, new_sku text, new_unit text)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE changed boolean;
BEGIN
    IF app.component_permission(ws,'manage_business_data') IS NOT TRUE OR app.component_permission(ws,'view_workspace') IS NOT TRUE THEN
        RAISE EXCEPTION 'master data permission required' USING ERRCODE='42501';
    END IF;
    IF kind='customer' AND operation='edit' THEN
        UPDATE public.parties SET display_name=new_name, updated_at=clock_timestamp()
            WHERE workspace_id=ws AND id=target AND display_name=prior_name;
    ELSIF kind='customer' AND operation='delete' THEN
        DELETE FROM public.parties WHERE workspace_id=ws AND id=target AND display_name=prior_name;
    ELSIF kind='catalog_item' AND operation='edit' THEN
        UPDATE public.catalog_items SET sku=new_sku, name=new_name, unit=new_unit, revision=revision+1, updated_at=clock_timestamp()
            WHERE workspace_id=ws AND id=target AND revision=prior_revision;
    ELSIF kind='catalog_item' AND operation='delete' THEN
        DELETE FROM public.catalog_items WHERE workspace_id=ws AND id=target AND revision=prior_revision;
    ELSE
        RAISE EXCEPTION 'invalid master data change' USING ERRCODE='22023';
    END IF;
    changed := FOUND;
    IF changed THEN
        INSERT INTO public.audit_events(workspace_id,actor_subject_id,action,entity_type,entity_id)
            VALUES(ws,current_setting('app.current_subject_id')::uuid,kind || CASE operation WHEN 'edit' THEN '_updated' ELSE '_deleted' END,kind,target);
    END IF;
    RETURN changed;
END $$;
ALTER FUNCTION app.change_master_record(uuid,uuid,text,text,text,bigint,text,text,text) OWNER TO umnia_master_editor;
REVOKE ALL ON FUNCTION app.change_master_record(uuid,uuid,text,text,text,bigint,text,text,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.change_master_record(uuid,uuid,text,text,text,bigint,text,text,text) TO umnia_business;
INSERT INTO schema_migrations(version) VALUES ('027_master_data_maintenance') ON CONFLICT DO NOTHING;
