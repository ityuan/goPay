---
version: 1
slug: "web-src-shared-overview-vue"
primary_target: "web/src/shared/Overview.vue"
related_targets: ["web/src/shared/DashboardTrend.vue"]
---

## Direction contract
THESIS: Implement the two user-approved GoPay dashboard prototypes as operating surfaces with real scoped data and useful follow-through actions.
OWN-WORLD: Existing emerald #079447 controls, #102e28 rail, #f5f7f6 ground, white thin-bordered 7px panels; Chinese system sans and tabular money; no marketing imagery.
STORY: Administrators inspect performance, channel quotas and real-time operational queues. Merchants inspect their own receipts, fees, refunds, ledger balance and recent orders.
FIRST VIEWPORT: Preserve the application shell. Show date filters above six admin metrics or four merchant metrics. Admin trend shares a row with operational queues, then channel table, merchant ranking and scoped health. Merchant trend shares a row with ledger summary, then recent orders and queues, then payment mix and quick links. Signature interaction: KPI and queue links carry their explicit statistical scope into existing workspaces.
FORM: User-selected high-fidelity comps output/design-proposals/dashboard-v1/admin-overview.png and merchant-workbench.png. seed: none (user-pinned composition).
FINISH: unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance
Operate mode; keep existing design identity. No raster is shipped as UI. Empty/error/forbidden states remain distinguishable. Business metrics use Beijing event-time boundaries and same-cutoff prior-period comparisons. Live queues are global for authorized administrators and scoped to the logged-in merchant otherwise. Ledger balance is explicitly book money, not bank availability. Monetary aggregates remain exact strings. Browser inventory currently has no enabled surfaces; verify through compilation, isolated DB and rendered markup, and disclose screenshot limitation.

Finish review: static detector [] and isolated MySQL/race/frontend tests passed. Fresh independent reviewer disposition recapture: no enabled browser surfaces, no desktop/mobile screenshots or comp-diff evidence. Limited static review found no confirmed material logic defects; visual fidelity is unverified. Implementation and actual data semantics documented in DESIGN.md and docs/dashboard.md. No shipping raster.
