# 05 — AI, Guardrails, Research Datasets & Simulation

## Two AI egress paths

```text
User -> input authorization/data minimization -> mode choice
 Managed -> akanesia-router (configurable target ports 20128/20127) -> response validator
 BYOK -> direct provider adapter (user-controlled model/provider) -> response validator
 -> policy + tool registry -> domain service -> audit
```

Router ports are user-provided configuration, not asserted API protocols. BYOK permits changing **own provider/model settings only**, not admin model registry.

## Guardrails and anti-hallucination as enforceable behaviors

- Input boundary: classify request and tenant, minimize PII, scrub secrets, block unsupported provider domains and SSRF, cap token/media/request size.
- Sandbox: no direct arbitrary SQL, no shell for model output, no executable uploaded documents, bounded CPU/RAM/time/storage, egress allowlist; no production DB secret inside file-processing worker.
- Tool registry: typed schemas, allowlist, per-workspace/policy `allowed_actions`, approval thresholds, rate limits, audit. No arbitrary tool declaration by model.
- Output validator: schema checks, allowed IDs, cross-workspace ownership, parameter bounds, known source citations for facts, no invented transactions. Model text is *untrusted*.
- Business source of truth: denda, tarif, pajak, HPP, payroll dihitung **deterministic code** dengan versioned rules. The model can explain but cannot approve an accounting result.
- Uncertainty handling: `VERIFIED`, `DERIVED`, `ESTIMATED`, `UNKNOWN` tags at field/report level. If historical evidence insufficient, block 'exact' claim.
- Managed AI metering: per-model input/output tokens + cost ledger, credit/quota policy; BYOK provider costs paid by user, UMNIA may meter platform tool usage separately.
- Tool calls can prepare drafts; posted payment/refund, payroll deduction, closed-period corrections require explicit authorization.

## Import/export UIDX

1. File quarantined and scanned. Determine type, sizes, content, Excel formula/macro presence, HTML/XML/CSV injection.
2. Parse safely within sandbox. Build structural representation: sheets, headers, styles, formulas, cell types, named ranges.
3. Map to module fields via exact IDs/SKU first, then aliases, then AI suggestions. Mark low confidence for human review.
4. Dry-run into staging tables with row-level errors and total reconciliation.
5. For EXPORT to user template, allow document engine to fill mapped cells, preserve protected formatting, use domain calculation engine for math, and compare totals to source.
6. Provide preview/diff; requiring confirmation before production import.
7. Save mapping template version; avoid replaying a new template without detecting structural drift.

## Simulation Dataset Registry

Every module must declare `simulation_dataset` manifest (including future modules). Sources:
- `tenant_clone`: point-in-time **isolated** copy subject to consent, minimization, masking and TTL.
- `synthetic`: AI-generated sample data referencing curated sources and deterministic domain constraints.

Owner's **Data Referensi & Simulasi** panel includes `Cari Referensi Terbaru`, `Periksa Data Lama`, `Perbarui Contoh`, `Lihat Sumber`, `Uji Simulasi`, `Setujui`, `Kembalikan Versi`, `Jadwalkan Pemeriksaan`.

Provenance record: module version, dataset version, locale, source URL, publication and retrieval dates, applicable period, license, reviewer, facts/assumptions, validation suites, state (`draft`, `reviewed`, `published`, `deprecated`). Web research produces a **proposal**, not automatically-trusted production rule. Changes tested and approved before publication. Reseach jobs run under constrained egress and quotas.

## Simulator invariants

- No production database credentials; simulation service executes under distinct role/network, no payment gateway creds, no email/SMS/WhatsApp/webhook output.
- Use structural module contract and domain deterministic services with simulation adapters.
- Explicit watermark `DATA PERCOBAAN`, scenario id, timestamp, source version and limitations in every preview/export.
- During merge from simulation branch, accept only validated changeset of allowed master data; do NOT merge payment/journal/salary transactions wholesale.
- Case simulations cover price errors, refund, payroll deduction *eligibility*, Finance edition change, package discounts, resource occupancy, inventory effects.

## Security QA

Prompt-injection file contains instructions to exfiltrate keys -> no secrets sent; cross-tenant tool IDs -> denied; AI proposes total inconsistent with calculator -> reject; prompt asks transfer funds -> demand separate authorization; BYOK endpoint localhost/internal IP -> reject by policy; mock dataset triggers real webhook -> test failure.

## v0.5 anti-hallucination and agent boundary

Product AI outputs follow `09-advanced-anti-hallucination.md`: model creativity/brainstorming is supported; any numerical output must be grounded by versioned calculator results and transaction provenance. Coding agents follow a separate task-evidence process. No provider/model output is an executable financial decision.


## Managed workspace AI

Configure the Business API with a dedicated gateway key in `UMNIA_AI_ROUTER_KEY` through the deployment's local secret configuration. The default model is `bansosmontera/glm-5.3-flash`. Override it with `UMNIA_AI_MODEL` when required. The native listener defaults to `127.0.0.1:20127`. Windows Compose uses `host.docker.internal`. Set `UMNIA_AI_ROUTER_PORT=20128` only for a gateway listening on that port. Restart the API after changing its configuration.

Chat reads its workspace from the request route and its user from the authenticated session. The API checks current membership, module access and read permissions before supplying business context. The model cannot select a workspace, execute SQL or post transactions. Switching workspaces starts a fresh conversation.

The simulation page lets the owner select an active module and a data source for playback. Workspace copies are temporary. Generated examples are clearly distinguished from recorded transactions.

## Business AI settings and usage analytics

Apply business migration 031 before the new API. Existing businesses use managed AI.
For BYOK, provision UMNIA_BYOK_MASTER_KEY as base64 of 32 random bytes via the
business service secret store. Keep it outside the database, Admin, web client,
logs and repository. Preserve the key separately for database recovery. Encrypted provider settings belong
to the full business database backup and are excluded from module exports. If lost,
affected owners or managers must replace their provider credential or switch to
managed AI. Do not rotate it without a re-encryption or re-entry plan.

GET and PUT /workspaces/{id}/ai-settings require an active owner or manager.
PUT mode byok requires provider openai or deepseek, model and api_key. Replace
the credential on every edit. PUT mode managed removes the stored ciphertext.
The API binds AES-GCM to business, provider and model. Chat, practice and
simulation requests go directly to the selected provider. There is no automatic
fallback. Pass the route returned by GET ai-chat back on POST. On HTTP 409
discard old history and display the new recipient before sending again.

Reapply operations/management.sql and update the broker together with Admin.
Analytics ranks allowlisted audit actions and distinct businesses per group
over 1, 7, 30 or 90 Jakarta calendar days including today. Daily income is the sum of recorded module subscription receipts, excluding tenant rental payments. Requests count even when inference fails.
Page views and time spent are outside this measure.
