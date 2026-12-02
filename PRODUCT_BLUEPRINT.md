# Product Blueprint: Small Business Bookkeeping App (v1)

> **Purpose:** Defines the **user-facing product** for Small Business v1—data, workflows, screens, onboarding, and accounting guardrails.
> **Scope Boundary:** Focuses strictly on product functionality and accounting behavior. Infrastructure, deployment splits, bank-aggregator tiers, and pricing/entitlements are handled separately in Flow 2 (`PROJECT_CONTEXT.md`).
> **Execution Rule:** Work strictly **one phase at a time** (Phases 1 through 6) unless explicitly instructed otherwise.

---

## Product Overview & Scope
- **Target Audience (v1):** Small Businesses (1–25 employees, agencies, contractors, local LLCs).
- **Core Capabilities:** Full double-entry general ledger supporting both **Cash-Basis** and **Accrual-Basis** reporting, automated bank/receipt reconciliation, event-driven AI document extraction (on upload to the app's Dropbox), complete user overrides with audit history, and full data exports.
- **Explicitly Out of Scope for v1 (Do Not Flag as Missing):**
  - *Consumer Tier:* Personal budget templates (e.g., 60/20/20), spending targets, savings goals.
  - *Large / Multi-Entity Tier:* Multi-entity workspaces, intercompany transfers/loans, consolidated multi-entity reports, S-Corp shareholder basis/officer compensation modules.

---

## Phase 1: User-Facing Data Model

### 1.1 Business Setup & Structure
- **1.1.1 Business Profile:** Legal name, DBA, address, contact info (email, phone, website), company logo (for invoices/reports), Tax ID/EIN, entity type (Sole Prop, LLC, S-Corp, C-Corp, Partnership).
- **1.1.2 Accounting Preferences:** Fiscal year start month/day, default currency, default reporting basis (`Cash` vs. `Accrual`), period lock / closing date.
- **1.1.3 Chart of Accounts (CoA):** Account code/number, account name, account type (`Asset`, `Liability`, `Equity`, `Income`, `Cost of Goods Sold`, `Expense`), sub-type, parent account (hierarchy), description, active/archived status, opening balance & opening balance date, default tax category mapping.
- **1.1.4 Tax Rates & Rules:** Tax rate name, jurisdiction/agency, percentage rate, compound/component tax support (if applicable), tax-exempt rules, tax-line mappings for year-end filing.
- **1.1.5 Users & Roles:** Name, email, role (`Owner`, `Admin`, `Staff/Member`, `Bookkeeper/CPA`), explicit permissions for viewing, entering, overriding reconciled items, unlocking periods, and exporting.

### 1.2 Money In (Customers & Sales)
- **1.2.1 Customers:** Name, company name, billing/shipping address, email(s), phone, default payment terms (e.g., Due on Receipt, Net 15, Net 30), tax-exempt flag + notes, active/archived status.
- **1.2.2 Products & Services Catalog:** Item name, optional SKU, description, default unit price/rate, taxable flag, default income CoA link, optional COGS/expense CoA link, active/archived status.
- **1.2.3 Estimates / Quotes *(Optional v1 — scope decision)*:** Estimate number, customer, issue/expiration dates, line items, discounts, tax, totals, notes, status (`Draft`, `Sent`, `Accepted`, `Declined`, `Expired`, `Converted`), linked invoice.
- **1.2.4 Invoices:** Invoice number, customer, issue/due dates, payment terms, line items (item, description, qty, rate, discount, tax rate, income account), subtotal, tax total, grand total, amount paid, balance due, notes/footer, recurring schedule config, attachments, status (`Draft`, `Sent`, `Viewed`, `Partially Paid`, `Paid`, `Overdue`, `Void`).
- **1.2.5 Customer Payments, Deposits & Credit Notes:** Payment date, customer, amount received, payment method, deposit/clearing account, reference/check number, invoice allocation(s) (supporting partial payments and multi-invoice payments), customer deposits/retainers, credit memos/refunds applied to invoices.

### 1.3 Money Out (Vendors, Bills & Expenses)
- **1.3.1 Vendors / Suppliers:** Name, company name, contact info, default payment terms, default expense CoA link, 1099-eligible flag, masked/encrypted Tax ID (SSN/EIN), W-9 attachment, notes, active/archived status.
- **1.3.2 Uploaded Source Documents (AI Dropbox):** Raw file (PDF/image), upload timestamp, uploader, document type (`Receipt`, `Vendor Bill`, `Statement`, `Other`), status (`Pending`, `Extracting`, `Needs Review`, `Approved`, `Linked`, `Failed`), raw AI-extracted payload (vendor, date, total, tax, line items, suggested CoA/tax categories, confidence), user override edits, linked transaction/bill/expense ID.
- **1.3.3 Expenses (Direct Purchases):** Date, vendor, payment account (bank, credit card, petty cash), payment method, reference number, line items (description, amount, CoA category, tax category, optional customer/billable tag), sales tax paid, total amount, memo, attached receipt(s).
- **1.3.4 Bills (Accounts Payable):** Bill number, vendor, bill/due dates, payment terms, line items, subtotal, tax, total, amount paid, balance due, attached vendor PDF, memo, status (`Draft`, `Open`, `Partially Paid`, `Paid`, `Overdue`, `Void`).
- **1.3.5 Vendor Payments, Credits & Reimbursements:** Payment date, vendor, payment account, payment method, reference, bill allocation(s) (partial & multi-bill), vendor credits/refunds, owner/employee out-of-pocket reimbursements (submitter, date, amount, receipt, reimbursement status).

### 1.4 Banking, Cards & Reconciliation
- **1.4.1 Financial Accounts:** Account name, institution, type (`Checking`, `Savings`, `Credit Card`, `Line of Credit`, `Loan`, `Petty Cash`, `Payment Clearing` e.g., Stripe/Square/PayPal), masked account number (last 4), linked CoA account, currency, last import/sync timestamp, current/statement balance.
- **1.4.2 Imported Bank Transactions:** Financial account, posted/transaction dates, bank description/payee, raw memo, signed amount, external unique ID / deduplication key, import batch reference, suggested match/category, review status (`Unreviewed`, `Matched`, `Categorized`, `Transfer`, `Excluded`).
- **1.4.3 Splits & Transfers:** Multi-line category splits constrained to equal the parent bank transaction amount; explicit linked transfers between two owned accounts so transfers never double-count as income or expense.
- **1.4.4 Reconciliation Records:** Financial account, statement start/end dates, beginning balance, statement ending balance, cleared balance, difference (`0.00` required to finalize), cleared transaction IDs, status (`In Progress`, `Reconciled`), reconciled timestamp/user, optional statement PDF.

### 1.5 Adjustments & Audit History
- **1.5.1 Manual Journal Entries:** Entry number/reference, date, memo, entry type (`Standard`, `Adjusting`, `Opening Balance`, `Closing`, `Payroll Summary`, `Owner Draw/Contribution`), balanced debit/credit line items (CoA account, amount, memo, optional customer/vendor), attachments, status (`Draft`, `Posted`, `Reversed`).
- **1.5.2 Override & Activity Log (Immutable):** Event ID, timestamp, user ID/name, action (`Create`, `Update`, `Override`, `Void`, `Reconcile`, `Period Unlock`), target entity type & ID, plain-English summary, `before_state`, `after_state`, user reason note.
- **1.5.3 Document Vault:** Searchable/filterable library of all uploaded receipts, bills, bank statements, W-9s, and contracts with file metadata, tags/categories, and bidirectional links to underlying records.

### 1.6 Reports, Tax Prep & Exports
- **1.6.1 Core Financial Statements:** Profit & Loss (Income Statement), Balance Sheet, Statement of Cash Flows—with date range, comparison periods, `Cash` vs. `Accrual` toggle, and transaction drill-down.
- **1.6.2 Operational Reports:** AR Aging, AP Aging, Income by Customer, Expenses by Vendor, Trial Balance, General Ledger Detail.
- **1.6.3 Tax-Ready Summaries:** Line-item Expense Totals by Tax Category, Sales Tax Liability Summary by jurisdiction, 1099 Contractor Payment Summary.
- **1.6.4 Full Data Exports:** Clean PDF, CSV, and Excel (`.xlsx`) exports, plus a one-click **Accountant Export Pack** (ZIP containing Trial Balance, GL, P&L, Balance Sheet, CoA, and optional source documents).

---

## Phase 2: Core Workflows & Automation

### 2.1 AI Document Dropbox Workflow
- Single or batch upload of receipts/vendor bills → automated extraction of vendor, date, total, tax, and line-item categories → lands in Review Queue alongside original file → user accepts or overrides any field → converts into a Direct Expense, AP Bill, or matches to an existing Imported Bank Transaction without duplicating entries.

### 2.2 Bank Import, Matching & Categorization Workflow
- Bank transactions enter via file upload (OFX/QFX/CSV/XLSX) or synced feed → duplicate detection prevents double-entry on overlapping date ranges → auto-matching proposes links to Invoices, Payments, Bills, Expenses, or Receipts → user confirms Match, Categorizes (with optional Split), links as Transfer, or Excludes → balanced double-entry journal lines post atomically.

### 2.3 Money In Workflow (Cash & Accrual)
- Create Invoice (or convert from Estimate) → deliver PDF/email → Accrual recognizes AR & Revenue on issue date; Cash recognizes Revenue only on payment date → accurately handles partial payments, multi-invoice payments, retainers/deposits, credit memos, refunds, and sales tax across both reporting bases.

### 2.4 Money Out Workflow (Direct vs. AP Bills)
- Record immediate purchases as Direct Expenses OR enter unpaid vendor invoices as AP Bills → track upcoming/overdue bills → apply full/partial payments or vendor credits → accurately reflects AP on Accrual and cash outflow date on Cash basis.

### 2.5 Monthly Reconciliation & Period Close Workflow
- Choose Financial Account → input bank statement ending date & ending balance → check off cleared transactions (auto-highlighting matched bank imports) → resolve discrepancies until difference equals `$0.00` → finalize reconciliation → optionally set/advance Period Lock date to protect closed months or tax years.

### 2.6 Manual Overrides & Adjusting Entries Workflow
- Users can override any AI extraction, suggested category, split, or transaction detail → standard edits log to immutable audit history → edits to reconciled items trigger a clear warning and require a reason note → edits in locked periods are blocked unless an authorized user performs an audited unlock or posts a current-period Adjusting Journal Entry.

---

## Phase 3: Screens, Navigation & UX

### 3.1 Navigation & Information Architecture
- Clean, uncluttered top-level structure that feels noticeably faster than QuickBooks (`Dashboard`, `Inbox / Dropbox`, `Banking`, `Sales`, `Purchases`, `Accounting`, `Reports`, `Documents`, `Settings`).

### 3.2 Business Dashboard
- High-signal summary: bank & credit card balances, net profit trend (Cash/Accrual toggleable), unpaid/overdue Invoices (AR), upcoming Bills (AP), and action badges for unreviewed Bank Transactions and AI Dropbox items.

### 3.3 Speed-First Review Queues
- **Bank Feed Queue:** Keyboard-friendly triage (`Match`, `Categorize`, `Split`, `Transfer`, `Exclude`), inline vendor/category creation, bulk actions, and clear visual cues for matched documents/invoices.
- **AI Dropbox Queue:** Split-screen layout (original receipt/PDF viewer on one side, editable extracted fields & line items on the other) with one-click approve, override, or match.

### 3.4 Operational & Ledger Workspaces
- Consistent list + detail views for Customers/Invoices/Payments, Vendors/Bills/Expenses, Chart of Accounts, Account Registers, Manual Journal Entries (with live debit/credit balance indicator), and Reconciliation.

### 3.5 Reports & Export Center
- Standardized report toolbar (`Date Range`, `Compare Period`, `Cash / Accrual Toggle`, `Export PDF/CSV/XLSX`) with clickable summary rows that drill directly into underlying General Ledger lines and attached source documents.

---

## Phase 4: Onboarding & Switching (First 15 Minutes)

### 4.1 Guided Initial Setup
- Fast setup flow capturing Business Profile, fiscal year, default reporting basis, and selecting an industry-standard Chart of Accounts template (or jumping directly to import).

### 4.2 Switching / Migration Importers
- User-friendly CSV/XLSX importers with column-mapping preview and validation for:
  - Chart of Accounts
  - Opening Trial Balance / Opening Balances (generating a balanced Opening Balance Journal Entry)
  - Customer & Vendor contact lists

### 4.3 First Bank Import & Saved Mapping Profiles
- First-run flow to import an initial bank statement (OFX/QFX/CSV/XLSX), interactively map CSV columns once, and save that mapping profile per bank/account for future imports.

---

## Phase 5: Trust, Roles & Accounting Guardrails

### 5.1 Role-Based Access Control (UI & API)
- Clear permission boundaries for `Owner`, `Admin`, `Staff/Member`, and `Bookkeeper/CPA` enforced on both backend endpoints and frontend UI (e.g., hiding/disabling period unlock, reconciliation overrides, or settings from unauthorized roles).

### 5.2 Override Visibility & Audit Drawer
- Every transaction, invoice, bill, and journal entry exposes a plain-English **Audit History** drawer showing original AI values vs. manual overrides, who made each change, when, and why.

### 5.3 Reconciled & Locked-Period Protection UX
- Clear lock badges on reconciled items and closed periods, confirmation warnings before modifying reconciled records, and a clean unlock-with-reason or adjusting-entry flow for closed periods.

---

## Phase 6: Product Scope Lock & Accounting Verification

### 6.1 Final v1 Feature Scope Lock
- Consolidate all P0/P1/P2 findings across Phases 1–5 into a final Small Business v1 product checklist (explicitly parking optional items that should wait until post-launch).

### 6.2 End-to-End Accounting Accuracy Checks
- Verify that every user-facing flow upholds core bookkeeping accuracy: no floating-point rounding drift, strictly balanced journal entries, zero duplicate transactions on overlapping imports, and penny-accurate Cash vs. Accrual reports across partial payments, refunds, credit notes, sales tax, and credit-card transfers.

