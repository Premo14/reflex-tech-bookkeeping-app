# Responsive UI Audit — reflex-tech-bookkeeping-app

> Autonomous responsive remediation per task brief. Desktop (1280px+, reference 1440px) is the visual benchmark and must be preserved. All checks run against the live dev stack (nginx :5173 → vite dev + Go backend + Postgres, demo data active).

## 0. Tech Stack & Build (auto-discovered)

| Item | Value |
|---|---|
| Frontend root | `frontend/` (React 19 SPA, single route `WorkspacePage`) |
| Styling | Tailwind CSS 4 (`@import "tailwindcss"` in `src/index.css`, CSS-first config, no `tailwind.config.js`) + custom CSS (theme tokens, `.fluid-kpi-*`, `.surface-glass`) |
| Framework | React 19.2, Vite 8, TypeScript ~6.0, Vitest 5 (jsdom) + Testing Library |
| Commands | `npm run build` (tsc -b && vite build) · `npm run lint` (eslint) · `npm test` (vitest run) · `npm run dev` |
| Live stack | OrbStack docker-compose (nginx 5173, backend 8080, Postgres 18) — running, healthy, demo data seeded |
| Existing responsive infrastructure | `utils/useViewportTier.ts` (mobile <640, tablet <1024), `fluid-kpi-xl/base` container-query classes, `DataTable` `mobileCardRender` pattern, sidebar rail / tablet drawer / mobile off-canvas (already implemented) |

**Baseline (pre-change):** `npm run build` ✅ · `npm test` ✅ (full suite) · `npm run lint` ✅

## 1. Verification Method

- CDP `Emulation.setDeviceMetricsOverride` for exact viewports: **1440 / 1024 / 768 / 430 / 375**.
- Programmatic geometry probe per route: `documentElement.scrollWidth ≤ innerWidth` (zero page-level horizontal overflow) + per-element bounding-rect sweep, excluding elements contained in a legitimate `overflow-x:auto/scroll` table wrapper or visually clipped (ellipsis) by an `overflow:hidden` ancestor.
- Visual screenshots per section/mod at 375px (harsh), 768px, 1440px (benchmark).
- Route coverage: Home (Overview KPIs, cash-flow chart, Bookkeeping Health, Review Queue), Ledger (Receipts/Invoices/Bank subtabs), Invoices & Bills (Invoices/Bills/Vendors & Customers), Reports (all 10 tabs), Accounting (Chart of Accounts / Bank Rules incl. New Rule editor / Period Lock & Close), Audit Logs, Settings, plus modals: Command Center (⌘K), Upload, Export Hub, Create Record (all 5 types via Expense path verified), Invoice Editor, Detail Drawer (expense + queue stepping), New Rule editor.
- Note: `StatementReconcileModal.tsx` and `AccrualHubModal.tsx` are **not mounted** in the live app (only referenced by unit tests) — out of runtime scope.

## 2. Global CSS / App Shell

| Area | Status | Notes |
|---|---|---|
| Root shell (`WorkspacePage`) | ✅ PASS | `flex h-dvh overflow-hidden`; main column `min-w-0`; page never horizontally scrolls at any tested width |
| Sidebar | ✅ PASS | Desktop rail 228px / collapsed 64px; tablet (640–1023) overlay drawer w/ backdrop + spacer; mobile off-canvas `fixed w-[min(248px,100dvw-48px)]` behind hamburger; auto-collapse on breakpoint change |
| Top header | ✅ PASS | `h-14`, icon-only actions below `sm`, ⌘K search hidden `<md` (mobile gets dedicated icon button), `+ Create` collapses to `+` below 400px |
| `index.css` | ⚠️ → FIXED | No `html/body` overflow safeguard — added defensive `overflow-x: clip` on `html, body` (belt-and-braces; app shell already contains it) |
| Typography fluidity | ✅ PASS | `fluid-kpi-xl/base` (vw + cqi clamps) on all KPI figures; body text 10–13px; no 4+ line header wraps observed |
| `tabular-nums` | ✅ PASS (spot) | Currency cells/figures consistently use `font-mono tabular-nums`; verified in KPIs, ledger rows, review queue, report tables |

## 3. Shared Components

| Component | Status | Notes |
|---|---|---|
| `ui/Modal.tsx` | ✅ PASS | `w-full max-w-[calc(100vw-1rem)]`, `max-h-[min(92vh,92dvh)]`, sticky header/footer, body `overflow-y-auto overflow-x-hidden`, focus trap, Esc |
| `ui/DataTable.tsx` | ✅ PASS | `overflow-x-auto` wrapper (table-exception pattern), mobile card layout via `mobileCardRender`, `min-w-0` on inputs |
| `ui/Select` / `Input` / `Button` / `Badge` / `Tooltip` / `ConfirmDialog` | ✅ PASS | `min-w-0`, fluid heights, icon-only fallbacks at narrow widths |
| `LedgerGrid.tsx` | ✅ PASS | Summary strip, tabs, row cards; filter popovers constrained; no overflow at 375 |
| `DetailDrawer.tsx` | ✅ PASS | Full-width at mobile, queue stepper, compact fields, internal scrolling |
| `reports/GeneralLedgerTab.tsx` | 🛑 → FIXED | **Defect:** JE line-item table — `w-28` code + `w-32` debit + `w-32` credit (368px fixed) exceeds the ~317px mobile content width: debit/credit amounts pushed off-screen (user must scroll internally to read amounts) and the account-name column crushed to 8-line wraps at 375px. Fixed with responsive column widths (below `sm`: code `w-14`, amounts `w-16 whitespace-nowrap`, `px-2` cells) so all four columns stay visible at 375px; desktop `sm:` values unchanged |
| `reports/*` other tabs | ✅ PASS | TB / A-R Aging / Tax Summary use internal `overflow-x-auto` tables (allowed table exception); Vendor Spend / A-R buckets / PL / CF / BS render as compact cards/grids at mobile |
| `workspace/Event*` (Overview, ReviewQueue, CommandCenter, ExportHub, Create, Filters) | ✅ PASS | 2-col KPI grid at mobile, collapsing filter clusters, popovers with `max-w-[calc(100dvw-1rem)]` |
| `InvoicingModal` + `invoicing/*` | ✅ PASS | 2×2 KPI grid, status chip wrap, DataTable→cards at mobile, Editor modal fits |
| `BillPaymentModal` / `VendorsCustomersModal` / `AccountManager` / `BankRulesTab` / `PeriodLockTab` / `AuditLogsView` / `AppSettingsModal` | ✅ PASS | Compact cards, 2-col form grids with `min-[360px]` queries, rule editor `w-full lg:w-[420px]`, no overflow |

## 4. Page / Route Checklist (all 5 widths)

| Route | 1440 | 1024 | 768 | 430 | 375 |
|---|---|---|---|---|---|
| Home | ✅ | ✅ | ✅ | ✅ | ✅ |
| Ledger (Receipts/Invoices/Bank) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Invoices & Bills (3 subtabs) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Reports (10 tabs) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Accounting (COA / Rules / Period Lock) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Audit Logs | ✅ | ✅ | ✅ | ✅ | ✅ |
| Settings | ✅ | ✅ | ✅ | ✅ | ✅ |
| Modals (Cmd/Upload/Export/Create/Editor/Drawer) | ✅ | — | — | — | ✅ |

Legend: ✅ = zero page-level overflow, zero unclipped off-viewport elements, no visual overlap/crowding in screenshots.

## 5. Fixes Applied

1. `frontend/src/index.css` — defensive `html, body { overflow-x: clip }` guard (guarantees zero horizontal page scroll at all widths; app shell already contained, this is depth-only).
2. `frontend/src/components/reports/GeneralLedgerTab.tsx` — responsive JE line-table columns for <640px (see §3). Desktop `sm:` layout untouched.

## 6. Assumptions & Decisions

- Internal horizontal scroll of the Trial Balance / A-R Aging / Tax Summary tables at ≤375px is **kept** (explicit "Table Exception" in the brief): these are ledgers with 5+ numeric columns; first identifier columns (Code / Account / Invoice #) remain visible, balances reachable via internal scroll.
- Account description spans in Chart of Accounts that clip with `text-overflow: ellipsis` are intentional truncation, not overflow.
- Pre-existing uncommitted work in the tree (backend + frontend, `apremo/double-entry` WIP) was **left untouched**; this branch's commits contain only the responsive changes listed in §5 (`RESPONSIVE_AUDIT.md` included).
- Viewport emulation via CDP device-metrics override (equivalent to Playwright viewport) at exact target widths; deviceScaleFactor=2.

## 7. Blockers / Needs Human Review

- None. (Browser daemon `browser-harness` 0.1.13 intermittently restarted mid-audit, producing transient `about:blank` frames — handled by re-navigation guard, not an app defect.)
