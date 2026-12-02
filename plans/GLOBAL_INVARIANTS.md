# Global Repository Invariants & Anti-Hallucination Contract (Qwen 3.8 27B)

> Every Hermes session executing a Work Order MUST obey EVERY rule in this file with zero exceptions.

## 1. Execution Discipline
1. **Read First:** Read ONLY the exact files and line ranges listed under `Read First` in the active Work Order before editing anything.
2. **Strict File Boundary:** Create, modify, or delete ONLY the files listed under `Files to Touch` in the active Work Order. Never refactor or format unrelated files.
3. **Complete Every Requirement:** Implement every numbered item and every test listed in the Work Order. Do not leave `TODO` comments, placeholder stubs, or skipped tests.
4. **Verify Before Finishing:** Run the exact `Verification Command` at the bottom of the Work Order and fix every compiler, `go vet`, `eslint`, `tsc`, or test error until it exits `0`.
5. **Do Not Git Commit:** The outer orchestrator (`scripts/run_hermes_plan.sh`) runs an independent verification gate and performs the `git commit` automatically after you finish.

## 2. Go Backend Invariants (`backend/`)
1. **Fiber v3 (`github.com/gofiber/fiber/v3`) — NOT v2:**
   - Handler signature is `func HandlerName(c fiber.Ctx) error` (`fiber.Ctx` is a **value interface**, NEVER `*fiber.Ctx`).
   - JSON body binding is `c.Bind().JSON(&req)` or `c.Bind().Body(&req)` — **NEVER** call Fiber v2 `c.BodyParser(&req)`.
   - Path params: `c.Params("id")`. Query params: `c.Query("key")`.
   - Status constants: `fiber.StatusOK`, `fiber.StatusCreated`, `fiber.StatusBadRequest`, `fiber.StatusForbidden`, `fiber.StatusNotFound`, `fiber.StatusConflict`, `fiber.StatusUnprocessableEntity`, `fiber.StatusInternalServerError` (or `net/http` equivalents).
2. **Integer-Cent Money Only (`backend/models/money.go`):**
   - Always store, sum, compare, and persist monetary values with `models.Money` (`Cents int64`), `models.NewMoney(dollars)`, `models.NewMoneyFromCents(cents)`, and `models.AllocateCentsProportionally(totalCents, weights)`.
   - **NEVER** use `float64` for money balances, sums, or debit/credit equality checks.
3. **Dual Database Compatibility (PostgreSQL + In-Memory SQLite for `go test`):**
   - Every SQL query and migration MUST succeed on both PostgreSQL (production) and SQLite (`go test`).
   - Wrap Postgres-only DDL (`ALTER TABLE ... DROP CONSTRAINT IF EXISTS`, `DO $$ ... $$`) inside `if isPostgres { ... }`.
   - Always include portable SQLite-safe statements (`DROP INDEX IF EXISTS ...`, `CREATE UNIQUE INDEX IF NOT EXISTS ...`).
4. **Canonical Status Enums (NEVER invent values):**
   - `ReviewStatus`: strictly `PENDING | APPROVED | IGNORED | WARNINGS_IGNORED | DELETED`. **NEVER** write `MATCHED` or `CONFIRMED`.
   - `AllocationStatus`: strictly `UNLINKED | PARTIALLY_ALLOCATED | BALANCED`.
   - `ClearedStatus`: strictly `UNRECONCILED | CLEARED | RECONCILED`.
   - `PaymentStatus` (on `Expense`): strictly `PAID | UNPAID | PARTIALLY_PAID`.
   - `JournalEntry.Status`: strictly `POSTED | UNCATEGORIZED | VOIDED` (plus `DRAFT` where specified).
5. **Audit Gateway & System Backup Registration:**
   - Every new mutating route (`POST`, `PUT`, `PATCH`, `DELETE`) added to `backend/routes/routes.go` MUST also be registered in `routeAuditRegistry` in `backend/middleware/audit_gateway.go`.
   - To attach custom audit metadata in any controller, use `middleware.EnrichAudit(c, func(ctx *middleware.AuditContext) { ctx.Metadata["key"] = val })`.
   - Every new GORM model MUST be registered in ALL THREE places:
     1. `DB.AutoMigrate(...)` in `backend/db/db.go`
     2. `setupSnapshotTestDB(t)` in `backend/controllers/snapshotController_test.go`
     3. `BuildSystemBackupJSON`, `SystemBackupRestorePayload`, and `ApplySystemBackupPayloadWithMode` in `backend/controllers/exportController.go`
6. **Closed-Period Enforcement:** Every mutating handler that accepts or modifies a dated accounting record MUST check `utils.IsDateInClosedPeriod(date)` and return HTTP `403` when true.
7. **Backend Test Helpers (`backend/controllers/helpers_test.go`):**
   - Use `setupTestDB(t)`, `t.Cleanup(teardownTestDB)`, `db.InitSchemaAndSeed(database)`, `newTestApp()`, `doSubledgerJSONReq(t, app, method, path, body)`, `doJSONMap(t, app, method, path, body)`, and `getGLNetCents(t, code, basis)`.

## 3. React / TypeScript Frontend Invariants (`frontend/`)
1. **Strict Dependency Allowlist (`frontend/package.json`):**
   - Runtime dependencies are ONLY: `react`, `react-dom`, `tailwindcss`, `@tailwindcss/vite`, `heic2any`, `pdfjs-dist`, `react-pdf`.
   - **FORBIDDEN IMPORTS (WILL BREAK BUILD):** NEVER import `lucide-react`, `@heroicons/react`, `axios`, `recharts`, `react-router-dom`, `@tanstack/react-table`, `zod`, `clsx`, or `date-fns`.
   - Use inline `<svg>` for all icons and charts.
   - Use `frontend/src/services/api.ts` helpers (`getJSON`, `postJSON`, `patchJSON`, `putJSON`, `deleteJSON`, `ApiError`) for all HTTP calls.
   - Use `formatCurrency` from `frontend/src/utils/formatCurrency.ts` and `formatDate`/`toLocalISODate` from `frontend/src/utils/dateUtils.ts`.
2. **Exact Existing UI Primitive Signatures (`frontend/src/components/ui/`):**
   - `Button`: `variant?: 'primary'|'secondary'|'danger'|'warning'|'ghost'|'info'|'purple'|'cyan'`, `size?: 'sm'|'md'|'lg'`, `isLoading?: boolean`, `glow?: boolean`.
   - `Badge`: `variant?: 'success'|'danger'|'warning'|'info'|'neutral'|'purple'|'cyan'`, `size?: 'sm'|'md'`, `glow?: boolean`.
   - `Modal`: `isOpen: boolean`, `onClose: () => void`, `title: React.ReactNode`, `children: React.ReactNode`, `footer?: React.ReactNode`, `maxWidth?: 'sm'|'md'|'lg'|'xl'|'2xl'|'4xl'|'5xl'|'6xl'`, `inline?: boolean`, `hideHeader?: boolean`.
   - `Input`: `label?: string`, `error?: string`, `icon?: React.ReactNode`, plus standard `<input>` HTML attributes.
   - `Select`: `label?: string`, `error?: string`, `searchable?: boolean`, `onChange?: (e: { target: { value: string } }) => void`.
   - Confirmations/alerts: `const { confirm, alert } = useConfirm();` from `frontend/src/components/ui/confirmContext`.
3. **Styling & Accessibility:**
   - Tailwind CSS v4 (`@import "tailwindcss"` in `src/index.css`). Follow the existing dark glass surface language (`bg-[#0a0c10]`, `border-white/10`, `surface-glass`, `text-zinc-300`, `text-white`).
   - Always format monetary numbers with `font-mono tabular-nums`.
   - Preserve zero horizontal page overflow at 375px mobile width (`min-w-0`, `overflow-x-auto` wrapper around wide tables).
4. **React 19 ESLint Rule `react-hooks/set-state-in-effect`:**
   - NEVER call `setState` synchronously inside a `useEffect` body (including calling a `useCallback` that sets `setLoading(true)` before its first `await`).
   - NEVER add `// eslint-disable-next-line` comments to silence warnings.
   - For derived/reset UI state, compute it during render. For async effects, use an async IIFE with `let active = true` and only call `setState` after `await` (or trigger initial state in event handlers).

## 4. Explicitly Out of Scope (DO NOT BUILD)
Do NOT implement any post-v1 parked items from `AUDIT_RESULTS.md` §6.2.3:
- Multi-user authentication / Users & Roles / RBAC
- Estimates / Quotes
- SMTP / email invoice delivery
- Products & Services SKU catalog
- Employee out-of-pocket Reimbursements
- Multi-currency FX conversion engine
- Server-side PDF rendering engine (client print-to-PDF stands)
- Live Plaid / bank-aggregator synced feeds
