# Pilot tools verification

Windows Compose, PostgreSQL 16, a disposable database through migration 042 and a synthetic owner. The web app used a real API and a separate QA archive role.

- Chromium at 360, 768 and 1366 pixels displayed the edition comparison and backup preview without document or comparison table overflow. The signed all-data download was reopened under a different filename. After removing one fixture customer and adding another, the review showed one missing and no conflict. Owner confirmation restored the missing customer. Both rows existed afterwards and the API still reported IDR 120,000 paid and 30,000 outstanding.
- The edition API test covers limited roles, a different business, entitlement, negative cash, reversal, omission of a private reason and unchanged installation. Independent source review found no blocking issue. This is a read-only comparison. It does not migrate or post entries, determine prices or activate the advanced edition.
- The [mobile check](pilot-mobile.md) covers Chromium installability and offline guidance. The [manual health check](../operations/local-health.md) is separate from starting services. Neither verifies a physical phone or production readiness.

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
