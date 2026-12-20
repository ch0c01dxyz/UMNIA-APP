#!/usr/bin/env python3
"""Validate UMNIA blueprint JSON schemas and task/module examples.

Requires: python3 -m pip install jsonschema (only for this architecture tooling).
No backend code is run. Reports structural compliance only.
"""
from __future__ import annotations
import json
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]

try:
    import jsonschema
except ImportError:
    print('ERROR jsonschema not installed; cannot claim schema validation', file=sys.stderr)
    raise SystemExit(2)


def read_json(path: Path) -> object:
    return json.loads(path.read_text(encoding='utf-8'))


def validate_backup_tables(owners: dict[str, str]) -> None:
    # Workspace archives do not own host identity, licensing, provider credentials, or audit records.
    # The core business archive owns parties, their contacts and catalog items.
    protected = set("identity_subjects workspaces workspace_memberships roles role_permissions "
                    "membership_roles sessions staff_invites audit_events module_entitlements "
                    "module_installations module_registry operator_audit_events workspace_ai_settings schema_migrations".split())
    core = {"parties", "catalog_items", "customer_contacts"}
    declared = set(owners)
    physical = set()
    create = re.compile(r'^\s*CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?(?:public\.)?([a-z]\w*)\s*\(', re.I | re.M)
    for migration in (ROOT / 'services/business-api/migrations').glob('*.sql'):
        physical.update(create.findall(migration.read_text(encoding='utf-8')))
    if invalid := declared & (protected | core):
        raise ValueError(f'Protected/core tables cannot belong to modules: {sorted(invalid)}')
    if missing := physical - protected - core - declared:
        raise ValueError(f'Business tables missing a backup owner: {sorted(missing)}')
    if unknown := declared - physical:
        raise ValueError(f'Backup policy refers to unknown tables: {sorted(unknown)}')


def validate(schema_file: str, glob: str, id_key: str) -> int:
    schema = read_json(ROOT / schema_file)
    jsonschema.Draft202012Validator.check_schema(schema)
    validator = jsonschema.Draft202012Validator(schema)
    files = sorted(ROOT.glob(glob))
    if not files:
        raise RuntimeError(f'No examples for {glob}')
    seen = set()
    owners: dict[str, str] = {}
    for item in files:
        data = read_json(item)
        validator.validate(data)
        ident = data[id_key]
        if ident in seen:
            raise RuntimeError(f'Duplicate ID {ident} in {item}')
        seen.add(ident)
        if glob.startswith('examples/') and not data['simulation_dataset']['required']:
            raise RuntimeError(f'Missing mandatory simulation dataset in {item}')
        if schema_file == 'schemas/module-manifest.schema.json':
            for table in data['backup']['tables']:
                if table in owners:
                    raise ValueError(f'Backup table {table} claimed by {owners[table]} and {ident}')
                owners[table] = ident
        if glob.startswith('tasks/') and not data['status'] == 'PLANNED':
            raise RuntimeError(f'Blueprint ticket falsely claims non-PLANNED status: {item}')
        print(f'PASS {item.relative_to(ROOT)}')
    if schema_file == 'schemas/module-manifest.schema.json':
        validate_backup_tables(owners)
    return len(files)


def main() -> int:
    m = validate('schemas/module-manifest.schema.json', 'examples/*.module.json', 'id')
    t = validate('schemas/agent-task.schema.json', 'tasks/*.json', 'id')
    required = [
        'README.md', 'FAST_TRACK.md', 'AGENTS.md', 'DESIGN.md',
        'docs/development/current-status.md', 'docs/decisions/ADR-013-optional-redis-pgbouncer.md',
        'docs/09-advanced-anti-hallucination.md', 'docs/10-agent-orchestration.md',
        'docs/11-deployment-matrix.md', 'docs/12-design-system-ux.md',
        'docs/13-detailed-phase-execution.md',
        'prompts/FRONTIER_LEADER.md', 'prompts/FLASH_WORKER.md', 'prompts/INDEPENDENT_REVIEWER.md',
    ]
    for rel in required:
        if not (ROOT / rel).is_file() or not (ROOT / rel).read_text(encoding='utf-8').strip():
            raise RuntimeError(f'Missing or empty: {rel}')
    print(f'VALIDATED: {m} module manifests, {t} agent tasks, {len(required)} required docs')
    print('SCOPE: structural JSON/docs only; NO runtime DB/Go/Nuxt/Docker/Apt tests executed')
    return 0


if __name__ == '__main__':
    try:
        raise SystemExit(main())
    except Exception as ex:
        print(f'FAIL: {type(ex).__name__}: {ex}', file=sys.stderr)
        raise SystemExit(1)
