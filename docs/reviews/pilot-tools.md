# Pilot tools verification

## A1 rental loss and recovery

On 2026-12-26 the Playwright case `loss recovery: owner approval, partial payment and cashier deposit balance` used the pilot web image from `27cd2e3` with an isolated API and PostgreSQL 16 on Windows Compose. The real entitlement CLI enabled the test business. Setup used the API for the agreed price, hold and handover. Three synthetic accounts used the UI for the remaining steps. The cashier read the payment history after each change.

| Event | Applied to bill (IDR) | Outstanding (IDR) | Customer deposit (IDR) |
| --- | ---: | ---: | ---: |
| Manager reports the loss and proposes a 50,000 charge | 0 | 300,000 | 0 |
| Owner approves the charge | 0 | 350,000 | 0 |
| Manager proposes a 320,000 payment | 0 | 350,000 | 0 |
| Owner approves payment | 320,000 | 30,000 | 0 |
| Owner checks the recovered unit and records it as ready | 300,000 | 0 | 20,000 |

The original 320,000 payment remained unchanged. The 50,000 reduction cleared 30,000 outstanding and credited the remaining 20,000 to the customer without a reversal. The cashier saw the resulting amounts in the browser and API. The unit returned to ready condition.

Separate API checks covered damage, late fees on partial returns, exchanges, corrections, settlement and archive recovery. This automated run used disposable data. A live pilot walkthrough with staff remains open.

## Earlier pilot checks

Windows Compose, PostgreSQL 16, a disposable database through migration 042 and a synthetic owner. The web app used a real API and a separate QA archive role.

- Chromium at 360, 768 and 1366 pixels displayed the edition comparison and backup preview without document or comparison table overflow. The signed all-data download was reopened under a different filename. After removing one fixture customer and adding another, the review showed one missing and no conflict. Owner confirmation restored the missing customer. Both rows existed afterwards and the API still reported IDR 120,000 paid and 30,000 outstanding.
- The edition API test covers limited roles, a different business, entitlement, negative cash, reversal, omission of a private reason and unchanged installation. Independent source review found no blocking issue. This is a read-only comparison. It does not migrate or post entries, determine prices or activate the advanced edition.
- The [mobile check](pilot-mobile.md) covers Chromium installability and offline guidance. The [manual health check](../operations/local-health.md) is separate from starting services. Neither verifies a physical phone or production readiness.

## Rental corrections and owner checkpoints

Windows Compose QA used synthetic PostgreSQL 16 data. The Windows migration command applied all 45 files twice on an isolated database. Migration 045 grants the dedicated archive role execution of the existing invoker function that checks component status. Before this grant, preview could succeed and commit would fail on receipt validation.

- A rental-only preview used to allow a missing IDR 5,000 damage charge to reappear after settlement. Pending and approved payments now block that repair. The paid amount remains IDR 150,000 and customer credit IDR 20,000. A Finance or full archive from before the payment also reports a conflict.
- A checkpoint after a correction restored the missing reversal and damage assessment once, retained another customer's newer payment and left IDR 175,000 in cash and IDR 10,000 in credit. The manager and cashier were denied. Reopening the older checkpoint did not undo the correction.
- Complete history restored an IDR 15,000 late fee using the handover rate. Without fixed fees, a rental archive restored the set and receipts despite a payment. An incomplete item-only repair was rejected during preview.

These are API checks on disposable data. They do not certify an operator restore on a live business.

## RustFS storage service

The Windows Compose image 1.0.4 passed readiness, signed S3 write/read, anonymous denial (403), deletion (404 on subsequent signed read), recovery from a downloaded copy and byte comparison with 64 KiB of synthetic binary data. This tests the storage service through its network alias. Business attachment permissions, retention and coordinated database and object recovery remain open.

Run from the repository root in a fresh PowerShell 7 process with Compose supporting !override. The test uses a unique project, a private network, scratch storage and throwaway credentials. Set UMNIA_STORAGE_QA_SUBNET to an unused private subnet if the default is occupied.

    $env:RUSTFS_ACCESS_KEY = [guid]::NewGuid().ToString('N').Substring(0,18)
    $env:RUSTFS_SECRET_KEY = [guid]::NewGuid().ToString('N')
    $qa = @('compose','-p',('umnia-obj-' + [guid]::NewGuid().ToString('N')),'-f','deploy/windows/compose.yml','-f','deploy/windows/tests/rustfs-qa.yml')
    try {
      docker @qa up --no-deps -d --wait --wait-timeout 60 rustfs
      if ($LASTEXITCODE) { throw 'RustFS startup failed' }
      Get-Content -Raw scripts/test-rustfs.sh | docker @qa exec -T rustfs sh -c 'tr -d "\r" | sh'
      if ($LASTEXITCODE) { throw 'RustFS round trip failed' }
    } finally {
      docker @qa down
    }

## Receivables in chat

The managed and direct DeepSeek routes used simulated provider responses in the Go integration test. Only the owner received the report flag. A browser test showed that a denied export clears the displayed report. A separate Chromium run at 360, 768 and 1366 pixels used a simulated chat answer and real QA report and export endpoints. The workbook contained 150000 billed, 120000 paid, 30000 outstanding and the scheduled year. Neither the private collection note nor the fixture email domain was present. No live third-party inference was made.

## Unit availability

The Unit page checks a single interval in WIB. The API uses one statement for the item, unit, live holds and current custody. Existing view permissions still govern this advisory read. It creates no reservation. New reservations still go through the locked hold operation and PostgreSQL overlap constraint.

Compose checks covered archived items, past and adjacent periods, concurrent holds, expiry while waiting for the lock and damaged or lost units. The QA browser used a real API with an available unit and an on-loan unit. The date conversion crossed a UTC day boundary. Invalid query shapes were rejected and changed dates cleared the result. Chromium rendered light and dark at 360, 768 and 1366 pixels.

## Payment correction evidence · migration 043

Windows Compose QA used PostgreSQL 16, private RustFS 1.0.4 and disposable manager and owner accounts. The API test ran against both RustFS and a TLS fixture. A duplicate conditional write returned 412. A missing object was recovered from the signed Finance archive after deleting the QA row and object. A mismatched object remained untouched. A cashier and an unrelated owner were denied. Deactivating Rental allowed Finance history access. Deactivating Finance denied both reading and republication.

Chromium exercised the Nuxt proxy and real API. A manager rejected an invalid file, previewed and enlarged an image, closed the viewer with Escape, cancelled without a POST, then saved once. The owner read the same proof before and after approval. Proof responses carried private, no-store. The preview and page fit at 360, 768 and 1440 CSS pixels in dark and light modes. These checks used synthetic data and do not certify a production storage deployment. See [configuration and archive limits](../operations/module-backup.md#optional-payment-correction-evidence).

## Pilot recovery on migration 044

On 21 December 2026 the local pilot ran both migrations. A new encrypted online backup restored to isolated PostgreSQL 16 in 3.49 seconds. Counts and digests matched for 55 tables and seven views. Application-role checks verified payment visibility for two owners and denial for an unrelated user. The pilot had no correction images. The image recovery evidence above used synthetic data in a signed Finance archive. The database drill alone does not prove object recovery.

## Catalog import

Windows Compose with PostgreSQL 16 passed 13 focused Go tests and vet. Coverage included cashier and other-business denials, duplicate and stale codes, empty units, the 200-row limit and audit counts. Twelve further races between manual creation and import left one complete winner and matching audit counts. Import locks serialize competing imports while allowing foreign key checks on ordinary writes. A conflicting manual write after verification aborts the full import.

Chromium exported two items from one test business and imported them into another. Mapping the same column twice was rejected. Preview left the target empty. Confirmation preserved both the text code 001 and a distinct code with a leading U+FEFF. The preview flagged the invisible character. Reimport showed errors with no save button. The preview fit at 360, 768 and 1440 pixels in both themes. Excel codes must be text to preserve leading zeros. Only the first worksheet is read. Inventory levels, physical units and prices are separate.

## Unit and rate import

Windows Compose on PostgreSQL 16 passed vet and ten targeted tests, including concurrent confirmation, invalid and mixed rows, authorization, scheduled rates, retired-rate replay, auditing and archive restore. Independent review identified a catalog edit lock conflict and stale confirmation after retirement. Edits and imports now share a workspace NO KEY UPDATE lock. Confirmation checks the catalog identity and revision, plus the number of price versions including retired ones for rates.

Three local Chromium scenarios covered catalog transfer, unit and rate templates, preview without writes, confirmation, duplicate unit rejection and rejection of dated history. Additional synthetic Excel cells verified that numeric SKU 12.5 remains unchanged, numeric 10000.0 becomes 10000 rupiah, fractional 1.500 is refused and a damaged unit under the heading Kondisi unit is blocked. Both previews fit at 360, 768 and 1440 pixels in both themes.

The first worksheet may contain up to 200 rows of data. Only new ready units and immediate IDR rates are supported. Use text cells for identifiers. Set schedules manually. No stock balances, existing rates or contracts are overwritten.

## Excel preview at the row limit

On 21 December 2026 Chromium on Windows Compose used the pilot Business API binary with isolated PostgreSQL 16 on migration 044. The previous 200-row preview measured 10,134 px high at the default desktop viewport. A preview now renders at most ten rows per page. The check and save requests still include every row. Changing the column mapping clears validation and returns to the first page.

The 200-unit and 200-rate fixtures each had incorrect entries on Excel lines 20, 63 and 201. The error view showed just these three lines at their original positions, measured 923 px high and offered no save action. Both previews fit 360, 768 and 1440 px in both themes. Keyboard paging focused the preview heading. The separate cross-business unit transfer test found a single conflict on line 12 when opening from page one.

After correcting each worksheet, confirmation from page two saved all 200 records. Checks matched all 400 exported codes with their serial and condition or rupiah amount and billing period. Reimport blocked all duplicates. The 200-row catalog and customer transfers also passed. These were sequential synthetic tests in Chromium. Physical device, screen reader and concurrent production load checks remain open.
