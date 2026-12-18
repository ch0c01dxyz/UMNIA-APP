# F2 rental outcomes and Finance Basic

Audit of `c208fe1b2ffb7f7f1baa017724e4539e2806272b` with additional regression assertions. Scope is the Business API on Windows Compose with isolated PostgreSQL 16 and migrations 001–035. 87 distinct top-level Go tests passed with no skips in the final runs. No pilot transactions or production data were used.

## What the tests establish

| Flow | Observed result | Regression test |
| --- | --- | --- |
| Agreed price | Historical prices survive subsequent changes. | TestAgreedPriceHistory |
| Return | Intact, damaged and lost units have distinct outcomes. A lost unit has a resolution time and no return time. Damaged and lost units cannot be allocated again. | TestCustodyDamagedLostOutcomes, TestCustodyDamagedLostAllocationGuards |
| Damage | A repeated IDR 5,000 assessment adds the charge once. Unpaid charges leave cash unchanged. Reversing the approved payment restores the full amount due, including damage. | TestDamageAssessmentRentalBill |
| Late return | The rate at handover applies. A partial return by courier adds IDR 5,000. A retry adds nothing. Returning the second component brings the total to IDR 15,000. | TestFixedLateChargeOnPartialReturn |
| Exchange | An unpaid IDR 150,000 rental exchanged for IDR 200,000 leaves the original bill and adds IDR 50,000. A subsequent downgrade to IDR 100,000 credits IDR 100,000 to the customer deposit. | TestPhysicalRentalExchange |
| Approval | Owners can confirm directly. A manager cannot approve an owner proposal. A correction requires a separate reversal record. | TestPaymentOwnerCanConfirmWithoutAnotherActor, TestPaymentApprovalManagerCannotApproveOwnerProposal, TestPaymentReversalFull |
| Excess payment | Change and deposit amounts do not settle a different rental. Concurrent deposit debits cannot take the balance below zero. | TestRentalOverpaymentAllocation, TestCustomerDepositAdjustments |

## Boundaries and open decisions

- [Exchange credits](../../services/business-api/migrations/024_rental_exchanges.sql) use agreed prices, regardless of payment collection. The example above leaves IDR 200,000 outstanding and IDR 100,000 in deposit. Review whether any unpaid difference should instead reduce debt before permitting credit. This audit preserves the existing exchange rule.
- Loss alone does not authorize a [damage assessment](../../services/business-api/damage_assessment.go). A set with both missing and damaged components can qualify for damage assessment. No replacement charge for lost property was specified.
- The [asset API](../../services/business-api/assets.go) checks condition for availability. The unit list does not expose that condition. No audited return to service after repair or recovery was identified. Prioritize visible condition labels before introducing a change of status.
- A payment reversal corrects the record. No cash refund workflow was requested. Tax treatment and production readiness remain outside this verification.

## Reproduction notes

Use a disposable database with the archive login enabled as in [CI](../../.github/workflows/ci.yml). Run the named Go tests in [Business API](../../services/business-api/) with the runtime, bootstrap and archive database URLs set. Check for skipped tests. Run TestCustodyRerunPreservesData on a fresh schema as well. The migration test now sorts access-control entries before comparison because regranting identical rights can reorder them. It still compares every grant.
