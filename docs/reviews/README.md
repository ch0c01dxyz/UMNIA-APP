# Review index

Start with the [verified checkpoint](../development/current-status.md) and [GitHub workflow](../development/github-workflow.md). Reports alongside this index retain their original task-specific conclusions and limitations; their historical status lines are not the current project status.

Keep concise contracts, decisions and acceptance summaries here. Keep new raw logs and temporary probes under ignored `.local/` or in linked GitHub Actions artifacts.

## Acceptance checks

- [20,000 active rental payments](active-payments-scale.md) covers directory, export and receivables response times on 043 and 044, plus sustained traffic and isolation across 100 businesses on 046.
- [Pilot visual review](pilot-visual-wib.md) covers page layout, WIB and signed-in keyboard navigation.
- [Pilot tools](pilot-tools.md) covers owner checkpoints, edition preview, payment correction images, the migration 044 recovery drill and Excel imports for catalog items, physical units and rates.
- [Managed AI and rental receivables](managed-ai-scope.md) covers model availability and role-specific access.

- [F2 rental outcomes and Finance Basic](f2-rental-finance-audit.md) covers the December 2026 integration checks and unresolved decisions.

## Current proposals

- [Independent Admin authentication](admin-authentication-design.md) proposes staff enrollment, sign-in, recovery and acceptance tests.

- [F2 Inventory Basic](f2-inventory-basic-contract.md) records the shipped counted-stock pilot, its acceptance evidence and the follow-up regression tests.

## Historical evidence packages

The following packages were removed from the current tree during the 2026-11-19 cleanup. Their original files remain available in Git history at the pinned implementation checkpoint and in the local hash-verified archive.

| Package | Pinned history |
| --- | --- |
| Foundation remediation | [Original review and evidence](https://github.com/ch0c01dxyz/UMNIA-APP/tree/be34a24e6f73e04c77263cecb1d43dd59e72c616/docs/reviews/f1-foundation-remediation-review) |
| Upgrade final guards | [Original evidence](https://github.com/ch0c01dxyz/UMNIA-APP/tree/be34a24e6f73e04c77263cecb1d43dd59e72c616/docs/reviews/f1-upgrade-final-guards) |
| Upgrade safety | [Original evidence](https://github.com/ch0c01dxyz/UMNIA-APP/tree/be34a24e6f73e04c77263cecb1d43dd59e72c616/docs/reviews/f1-upgrade-safety-review) |
| Windows review fixes | [Original scripts and evidence](https://github.com/ch0c01dxyz/UMNIA-APP/tree/be34a24e6f73e04c77263cecb1d43dd59e72c616/docs/reviews/f1-windows-review-fixes) |

The API workflow helper still used by the Windows upgrade scenarios now lives at [deploy/windows/tests/api-workflow.sh](../../deploy/windows/tests/api-workflow.sh). Its content is unchanged; the active caller uses the new path.

The local transition archive also preserves unpublished session contracts, accepted UI05 R1 packets, prompts and review evidence. They are indexed locally rather than committed as hundreds of historical working files.
