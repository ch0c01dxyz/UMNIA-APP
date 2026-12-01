# 07 — Pricing, Tax, Storage, Backup & Operations

## Billing model

`product = module | bundle | ai_usage | storage | white_label | api` with per-day/week/month/year rates, free trials, entitlements, per-workspace quota, time-bound promo. Platform Owner controls list prices, effective dates, discounts and approval changes. Prices and entitlements versioned; old invoices never silently repriced.

Example user-proposed seed prices (not validated margin): Inventory Basic Rp1.000/day; Rp5.000/week; Rp25.000/month. AI first month free then per request/time/tokens based on selected exclusive billing plan; white-label 7-day trial, recurring duration pricing; API free; workspace included 10GB logical attribution. Storage overage Rp5.000/GB/month or Rp50.000/GB/year. Do not charge per-request and per-token simultaneously without explicit agreement.

Metering: usage event id, workspace, meter, period, units, token input/output model, provider cost, billed amount, deduplication. Use credit ledger/prepaid balance or accumulated invoices for micropayments to avoid gateway fees per Rp10 event. BYOK usage is provider-billed, but platform service charges if any must be disclosed.

## Rental returns and daily late fees (pilot requirements)

Each rental business chooses its daily fee method and amount or percentage in its own settings. Both a single return and several partial returns are supported by the proposed policy. Record which physical items are received on each return. For the Surabaya pilot, count calendar days in Asia/Jakarta starting the day after the agreed due date, through the local date the item is returned. Multiple returns on the due date incur no late fee.

Keep the component list on the physical set. At handover, retain the exact revision of its codes, names and acquisition costs. Staff can check in all components together or in separate batches. The set stays on loan while any component is outstanding. Existing handovers and units with an empty list use the original whole-unit return workflow.

Each business chooses which date counts for courier returns in rental settings. The initial choice is the date the business physically receives the goods. The alternative is the date the customer hands the parcel to the courier. Keep the choice from handover for that rental. For example, with a 1 December due date, a parcel handed to the courier on 2 December and received by the business on 4 December is one day late under the dispatch rule or three days late under the receipt rule. Staff still record physical receipt when they inspect the goods. An in-person return always uses the local receipt date. A loss declaration records when the item was declared lost and leaves its physical receipt and effective return dates empty.

- **Fixed amount.** Charge the configured daily amount for each overdue physical item. For a 1 December due date, if one item returns on 2 December and another on 3 December, the charge at IDR 10,000 per item-day is IDR 30,000.
- **Percentage of acquisition cost.** For a standalone item, use its acquisition cost. For a rented set, the reference cost is the sum of the acquisition costs of all items in that set. The six items in the [Knight set fixture](../examples/fixtures/surabaya-cosplay-rentals.json) cost IDR 3,050,000 in total, giving a daily amount of IDR 61,000 at 2% for the whole set.
- **Percentage of rental price.** The base is the agreed rental fee for the original rental period. The daily percentage is configured by the business.

For either percentage method, the owner chooses a **partial-set rule** in rental settings. Use **Overdue items' share of set cost** as the initial selection. For each overdue calendar day, multiply the percentage charge for the entire set by the acquisition cost of the items still overdue that day divided by the acquisition cost of all items in the rented set. Under **Whole set**, charge the full percentage amount once per overdue set per day while any item remains outstanding. In either mode an item returned on an overdue date counts for that day and drops out on the following day. A fully returned set accrues no further fees. Fixed fees continue to count overdue item-days independently of this setting.

### Examples in the owner's rental settings

Show a worked example beside the daily rate before the owner saves a change. Recalculate it when the owner changes the method, rate or partial-set rule. Label it as a simulation. For a fixed fee, show the number of overdue physical items. For a percentage, show the selected base and the partial-set rule.

Use the same scenario across methods so the owner can compare them: the Knight set costs IDR 3,050,000 and rents for IDR 400,000 for the agreed period. Only its IDR 200,000 brooch comes back one day late.

| Method and example input | Overdue items' share of set cost (default) | Whole set |
| --- | --- | --- |
| Fixed, IDR 10,000 per item per day | 1 brooch × 1 day × IDR 10,000 = IDR 10,000 | Same IDR 10,000. The partial-set selector applies only to percentages. |
| Acquisition cost, 2% per day | 2% × IDR 200,000 = IDR 4,000 | 2% × IDR 3,050,000 = IDR 61,000 |
| Agreed rental fee, 5% per day | 5% × IDR 400,000 × (200,000 / 3,050,000) ≈ IDR 1,311 | 5% × IDR 400,000 = IDR 20,000 |

For example, if the owner changes the acquisition rate from 2% to 3% with the same late brooch, the preview shows IDR 6,000 under the default rule or IDR 91,500 under Whole set. The approximate rental-fee result illustrates the cost share.

**Optional late-fee rounding.** In the same rental settings as the daily fee method and partial-set rule, provide a **Round late fees** switch, initially off. The owner can turn it on or off at any time, preview the result and save the choice for their own business. Reopening settings must show the saved state. Turning it off restores the unrounded preview and keeps late fees enabled. With it off, apply no business rounding increment. With it on, show the applicable rounding rule and its effect in the same preview. Apply the rule once to the accumulated late-fee subtotal for the calculation, before displaying the resulting charge. Keep the daily rates and item cost shares at calculation precision.

For example, a standalone item rents for IDR 75,000 and returns one day late at 5% of the agreed rental fee. The preview with rounding off shows IDR 3,750. With rounding on, an example rule of nearest IDR 1,000 shows IDR 3,750 → IDR 4,000. This increment and direction are illustrative. The supported rounding rules and the settlement precision for fractional rupiah remain to be specified.

## Adaptive Tax Engine

- Tax rules by jurisdiction (national/region/city), service taxonomy, tax obligation/status, place, effective interval, version, tax-included/excluded flag, DPP basis, rounding, overrides approval.
- PPN (Pajak Pertambahan Nilai) is distinct from PBJT regional taxes and other sector obligations. Do not default all business to 11%, do not infer PKP status.
- Always compute tax **before final total is finalized** when exclusive; display price + tax = total; for inclusive prices back-calculate according to legal rule. Snapshot applied rule on transaction, not re-evaluate historical posted invoices on updates.
- Tax rules require source evidence, effective date, review/approval, validation tests and legal/accountant review; rule updates cannot silently rewrite already-posted documents.

## Financial reporting

- Finance Basic: kas masuk/keluar, operational margin; do not label complete SAK EMKM accounting unless required recognition and books are present.
- Finance Advanced: proper chart of accounts, journal, ledger, reconciliation, position statement, profit/loss, notes, period comparison, discrepancy notes.
- Verify framework applicability and completeness for SAK Indonesia untuk EMKM on official IAI references before compliance claims.

## Storage adapter

Application stores durable metadata in PostgreSQL: `object_id`, `workspace_id`, `provider`, `bucket`, `key`, `sha256`, `size`, `mime`, `encrypted`, `classification`, `retention_until`, `created_at`. Use opaque keys, not user filenames; scan uploads; presigned URL TTL and access checks; quota logical attribution by tenant rather than raw shared DB disk metrics.

RustFS deployment constraints: ensure selected object operations are covered by current compatibility matrix; encrypt and authenticate; external backup; validate GET/PUT/HEAD, multipart, presigned, object versioning, list, overwrite, metadata, retention. Future AWS S3 migration: copy through API, checksum and object metadata roundtrip, mapping version identifiers, cutover read-only window, verification and rollback plan. Encrypted RustFS object formats are not automatically portable at file-system level.

## Backup/restore

- `Titik Aman` = business checkpoint; **not** disaster recovery backup.
- Business history correction = compensating records; never rewrite posted payments.
- Workspace export/restore = consistency-group with metadata+object manifests+schema versions; restore to isolated staging first, validate hashes/row counts/journal, then authorized merge/recovery plan.
- Platform DR = PostgreSQL base backups + WAL/PITR and separate RustFS object backup. PG PITR restores full cluster not arbitrary workspace: select tenant restore requires staging cluster + controlled extraction.
- Off-host encrypted backups and practiced restore drill are mandatory; source and backup credentials separated.
- Track backup schedule, health, last verified restore, integrity, RPO/RTO (targets are **TBD** until benchmark and budget), retention and legal deletion requirements.

## Operational readiness

Metrics: request latency p50/p95/p99, DB connections, memory per service, storage latency, queue lag, failed module transitions, corrected vs failed transactions, AI validation blocks, lost webhook retries, backup freshness, restore duration, cross-tenant access denials. No logs with raw secrets or unauthorized sensitive PII.
