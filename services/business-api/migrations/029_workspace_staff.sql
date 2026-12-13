ALTER TABLE workspace_memberships
    ADD COLUMN IF NOT EXISTS display_name text NOT NULL DEFAULT '' CHECK (char_length(display_name) <= 120),
    ADD COLUMN IF NOT EXISTS revision bigint NOT NULL DEFAULT 0;

INSERT INTO roles (name,description) VALUES
    ('operations','Staf operasional'), ('auditor','Pemeriksa')
ON CONFLICT (name) DO NOTHING;
INSERT INTO role_permissions (role,permission) VALUES
    ('operations','view_workspace'), ('operations','manage_business_data'),
    ('auditor','view_workspace'), ('auditor','view_members'), ('auditor','view_audit')
ON CONFLICT DO NOTHING;

-- The owner creates their membership during onboarding. Staff enroll through
-- accept_invite. Workspace identity and ownership are immutable here.
CREATE OR REPLACE FUNCTION app.is_workspace_owner(ws uuid)
RETURNS boolean LANGUAGE sql STABLE SECURITY INVOKER SET search_path=pg_catalog,pg_temp AS $$
    SELECT ws=NULLIF(current_setting('app.current_workspace_id',true),'')::uuid AND EXISTS (
        SELECT 1 FROM public.workspaces w WHERE w.id=ws
        AND w.owner_subject_id=NULLIF(current_setting('app.current_subject_id',true),'')::uuid
    );
$$;
REVOKE ALL ON FUNCTION app.is_workspace_owner(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.is_workspace_owner(uuid) TO umnia_business;

-- Preserve workspace row locks used to serialize rental transactions.
CREATE OR REPLACE FUNCTION app.guard_workspace_identity() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    IF NEW.id <> OLD.id OR NEW.owner_subject_id <> OLD.owner_subject_id THEN
        RAISE EXCEPTION 'workspace identity is immutable';
    END IF;
    RETURN NEW;
END;
$$;
CREATE OR REPLACE TRIGGER guard_workspace_identity BEFORE UPDATE OF id,owner_subject_id ON workspaces
FOR EACH ROW EXECUTE FUNCTION app.guard_workspace_identity();
DROP POLICY IF EXISTS staff_workspace_delete ON workspaces;
CREATE POLICY staff_workspace_delete ON workspaces AS RESTRICTIVE FOR DELETE TO umnia_business USING (false);
DROP POLICY IF EXISTS staff_membership_insert ON workspace_memberships;
CREATE POLICY staff_membership_insert ON workspace_memberships AS RESTRICTIVE FOR INSERT TO umnia_business
WITH CHECK (app.is_workspace_owner(workspace_id) AND status='active'
    AND subject_id=NULLIF(current_setting('app.current_subject_id',true),'')::uuid);
DROP POLICY IF EXISTS staff_membership_update ON workspace_memberships;
CREATE POLICY staff_membership_update ON workspace_memberships AS RESTRICTIVE FOR UPDATE TO umnia_business
USING (app.is_workspace_owner(workspace_id)
    AND subject_id<>NULLIF(current_setting('app.current_subject_id',true),'')::uuid
    AND app.is_member(workspace_id,NULLIF(current_setting('app.current_subject_id',true),'')::uuid));
DROP POLICY IF EXISTS staff_membership_delete ON workspace_memberships;
CREATE POLICY staff_membership_delete ON workspace_memberships AS RESTRICTIVE FOR DELETE TO umnia_business USING (false);
DROP POLICY IF EXISTS staff_role_insert ON membership_roles;
CREATE POLICY staff_role_insert ON membership_roles AS RESTRICTIVE FOR INSERT TO umnia_business
WITH CHECK (app.is_workspace_owner(workspace_id)
    AND app.is_member(workspace_id,NULLIF(current_setting('app.current_subject_id',true),'')::uuid)
    AND ((subject_id=NULLIF(current_setting('app.current_subject_id',true),'')::uuid AND role='owner')
      OR (subject_id<>NULLIF(current_setting('app.current_subject_id',true),'')::uuid
          AND role IN ('manager','cashier','operations','auditor'))));
DROP POLICY IF EXISTS staff_role_delete ON membership_roles;
CREATE POLICY staff_role_delete ON membership_roles AS RESTRICTIVE FOR DELETE TO umnia_business
USING (app.is_workspace_owner(workspace_id)
    AND app.is_member(workspace_id,NULLIF(current_setting('app.current_subject_id',true),'')::uuid)
    AND subject_id<>NULLIF(current_setting('app.current_subject_id',true),'')::uuid);
DROP POLICY IF EXISTS staff_role_update ON membership_roles;
CREATE POLICY staff_role_update ON membership_roles AS RESTRICTIVE FOR UPDATE TO umnia_business USING (false);

-- An invitation enrolls a new member once. Existing access is managed by the owner.
CREATE OR REPLACE FUNCTION app.accept_new_staff_invite(p_workspace_id uuid, p_subject_id uuid, p_token_hash text)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    invitation public.staff_invites%ROWTYPE;
BEGIN
    SELECT * INTO invitation FROM public.staff_invites
    WHERE workspace_id = p_workspace_id AND token_hash = p_token_hash
      AND used_at IS NULL AND expires_at > now()
      AND role IN ('manager', 'cashier', 'operations', 'auditor')
    FOR UPDATE;
    IF NOT FOUND OR NOT app.has_permission(p_workspace_id, invitation.invited_by, 'invite_members') THEN
        RAISE EXCEPTION 'invite invalid, expired, or already used';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM public.identity_subjects WHERE id = p_subject_id AND lower(email) = lower(invitation.email)) THEN
        RAISE EXCEPTION 'invite email does not match subject';
    END IF;
    INSERT INTO public.workspace_memberships(workspace_id, subject_id, status)
    VALUES (p_workspace_id,p_subject_id,'active') ON CONFLICT DO NOTHING;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'membership already exists';
    END IF;
    INSERT INTO public.membership_roles(workspace_id,subject_id,role)
    VALUES (p_workspace_id,p_subject_id,invitation.role);
    UPDATE public.staff_invites SET used_at = now() WHERE id = invitation.id;
    INSERT INTO public.audit_events(workspace_id,actor_subject_id,action,entity_type,entity_id)
    VALUES (p_workspace_id,p_subject_id,'invite_accepted','staff_invite',invitation.id);
    RETURN invitation.role;
END;
$$;
REVOKE ALL ON FUNCTION app.accept_new_staff_invite(uuid,uuid,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.accept_new_staff_invite(uuid,uuid,text) TO umnia_business;

REVOKE EXECUTE ON FUNCTION app.accept_invite(uuid,uuid,text) FROM PUBLIC, umnia_business;

INSERT INTO schema_migrations(version) VALUES ('029_workspace_staff') ON CONFLICT DO NOTHING;
