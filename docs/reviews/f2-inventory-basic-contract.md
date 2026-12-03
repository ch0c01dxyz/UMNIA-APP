# F2 Inventory Basic pilot contract

The pilot shipped in [PR #13](https://github.com/ch0c01dxyz/UMNIA-APP/pull/13). [PR #14](https://github.com/ch0c01dxyz/UMNIA-APP/pull/14) corrected provisioning on retained installations. The evidence below uses the December 3 integration checkpoint. [Integration CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/46931829906)

## Outcome

The owner activates Inventory Basic for an entitled workspace. Authorized staff choose a catalog item, post a stock receipt or issue, and see the current quantity and movement history. An owner can correct a posted mistake by recording a linked reversal. A simple proof starts with 10 units received, issues 3, and reverses that issue to restore 10. The history contains all three movements and the audit events identify their actors.

## Pilot scope

| Decision | Implemented pilot scope |
| --- | --- |
| Counted goods and units | Enroll individual catalog SKUs for counted stock. Each SKU uses one existing catalog unit and positive whole quantities. Snapshot that unit when the SKU is enrolled. |
| Stock location | One stock pool per workspace. The balance key is the workspace and catalog item. |
| Corrections | An owner posts one full reversal per original receipt or issue with a reason and source reference. A reversal must leave a non-negative balance. A replacement movement then records the corrected quantity. |

The operator grants Inventory Basic for the workspace before owner activation. The pilot supports one pool, whole units and owner-only reversals. Transfers, fractional units, valuation and procurement are outside its scope.

## Posting and reading

1. Use tenant-scoped foreign keys on enrollment, movement, and reversal links. A movement records workspace, item, recorded unit, kind, quantity, event ID, source reference, actor, and server time. A reversal also references the original movement and records its reason. Keep the ledger append-only and write its audit event in the same database transaction.
2. Reuse tenant transactions and the workspace lock for posting, eligibility checks, and activation or entitlement changes. Verify the authorized stock scope inside that transaction before processing a replay or making a new write. Use the existing UUID `Idempotency-Key` convention scoped to the workspace and normalized request. An identical replay returns the original movement and emits no additional audit event. A changed payload with the same key returns a conflict.
3. Derive the balance from the signed sum of committed movements for the workspace and item. Use PostgreSQL exact arithmetic and canonical integer strings at the browser boundary. Reject out-of-range quantities, overflow, and any movement that would make the balance negative. Use a grouped balance read and an indexed, deterministically paginated history read.
4. Require `view_workspace` for reads. Live balances and stock writes require effective module access. Receipts and issues also require `manage_business_data`. Restrict reversals to the workspace owner. Keep authorized history readable after deactivation or revoked entitlement. Retain the ledger, unit snapshot, and audit when access changes.

## Acceptance evidence

| Requirement | Evidence at the integration checkpoint |
| --- | --- |
| Activation, posting and recovery | The browser test activates Inventory Basic, receives 10, rejects an issue of 11, issues 3 and reverses the issue to restore 10. It retries a committed receipt after simulated response loss with the same key and displays the maximum quantity of 9223372036854775807 exactly. [Browser scenario](https://github.com/ch0c01dxyz/UMNIA-APP/blob/410525d3a00cd2f5b8e1259fbd560dc1c839ce31/apps/web/e2e/owner-flow.spec.ts#L7699) |
| Ledger integrity and concurrent writes | The PostgreSQL test exercises competing issues, duplicate and conflicting requests, duplicate reversal, audit failure rollback and both orderings of stock enrollment against serialized asset creation. [Ledger tests](https://github.com/ch0c01dxyz/UMNIA-APP/blob/410525d3a00cd2f5b8e1259fbd560dc1c839ce31/services/business-api/inventory_integration_test.go) |
| Entitlement, roles and retention | The same test exercises the operator grant, cashier and cross-workspace denial, owner-only reversal, denial after deactivation, a queued post during revocation and retained history after revocation and migration rerun. [Ledger tests](https://github.com/ch0c01dxyz/UMNIA-APP/blob/410525d3a00cd2f5b8e1259fbd560dc1c839ce31/services/business-api/inventory_integration_test.go) |

## Follow-up verification

[PR #23](https://github.com/ch0c01dxyz/UMNIA-APP/pull/23) added both regression cases to the PostgreSQL ledger suite. The Business API job passed on the merge commit. [Test source](https://github.com/ch0c01dxyz/UMNIA-APP/blob/ce6aadf03e8672c2e299f402dec8360ebfa77d74/services/business-api/inventory_integration_test.go) and [post-merge Business API check](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/47018020104/job/143952345680).

- **Tied timestamps.** Three movements share one recording time. The test reads two consecutive pages from a fixed ledger and checks each page against its expected IDs in descending order.
- **Deactivation during a stock issue.** The test waits until PostgreSQL shows the stock writer blocked behind deactivation. Deactivation completes successfully, the queued issue receives HTTP 403, and the balance is still 10 units after reactivation.
