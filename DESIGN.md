# GoPay UI design

Existing visual identity is preserved. This document records the dashboard implementation rather than replacing the rest of the application design.

- Operate surfaces: dense Chinese payment administration, clear scope, truthful operational states, exact tabular amounts, visible follow-through actions.
- Existing primary: `#079447`; white panels, pale gray-green canvas, dark green navigation. Use the inherited system / PingFang SC / Microsoft YaHei sans stack.
- Dashboard panels use thin gray-green borders, 7px corners, 16px gaps; titles 24px, module headings 17px, body 13px. Green highlights key amounts; amber and red are reserved for status or quota warnings.
- Admin: six metrics, trend with live queues, channel table, merchant ranking and scoped health. Merchant: four metrics, trend with book-balance summary, recent payments with own queues, method mix and quick links.
- Reflow metrics at 1280px, stack main rows at 1020px, compact controls at 600px. Dense tables scroll within their panel. Keyboard focus remains visible, chart points support arrow keys, and reduced-motion preferences are respected.
- Use loading, empty, forbidden and unavailable states separately. Data-driven zero is different from unavailable. Do not invent activity, upstream health or bank availability.
- Approved visual references: `output/design-proposals/dashboard-v1/admin-overview.png` and `merchant-workbench.png`. These are design references only; no raster is imported into the shipped UI.
- Runtime statistical semantics and test scope: [dashboard documentation](docs/dashboard.md). Screenshot-based visual fidelity remains unverified because browser surfaces are unavailable in this session.
