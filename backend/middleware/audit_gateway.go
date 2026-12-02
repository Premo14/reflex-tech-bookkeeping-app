package middleware

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/models"

	"github.com/gofiber/fiber/v3"
)

const (
	auditLocalsKey       = "audit_gateway_context"
	maxRequestBodyBytes  = 16 * 1024
	maxResponseBodyBytes = 8 * 1024
)

// AuditContext allows controllers to optionally enrich the gateway-recorded
// ActivityAuditLog entry with domain-specific metadata or summary overrides.
type AuditContext struct {
	Action     string
	Category   string
	EntityType string
	EntityID   string
	Summary    string
	Metadata   map[string]interface{}
}

// EnrichAudit invokes fn with the request's AuditContext when present.
func EnrichAudit(c fiber.Ctx, fn func(*AuditContext)) {
	if c == nil || fn == nil {
		return
	}
	if raw := c.Locals(auditLocalsKey); raw != nil {
		if ctx, ok := raw.(*AuditContext); ok && ctx != nil {
			fn(ctx)
		}
	}
}

type routeAuditSpec struct {
	Action     string
	Category   string
	EntityType string
	Summary    string
}

var skipPreviewRoutes = map[string]bool{
	"POST /api/rules/preview":                    true,
	"POST /api/items/exclude-preview":            true,
	"POST /api/items/exclude-bulk-preview":       true,
	"POST /api/imports/bank-statement/preview":   true,
	"POST /api/imports/coa/preview":              true,
	"POST /api/imports/trial-balance/preview":    true,
	"POST /api/imports/counterparties/preview":   true,
}

var routeAuditRegistry = map[string]routeAuditSpec{
	// AI Queue
	"POST /api/ai/clear-recent": {Action: "CLEAR", Category: "SYSTEM", EntityType: "ai_queue", Summary: "Cleared recent AI extraction history"},

	// Uploads & Document Vault
	"POST /api/upload":                  {Action: "UPLOAD", Category: "UPLOADS", EntityType: "file", Summary: "Uploaded document"},
	"PATCH /api/documents/:source/:id":  {Action: "UPDATE", Category: "UPLOADS", EntityType: "document", Summary: "Updated document metadata"},

	// Guided Migration & Spreadsheet Mapping Profiles
	"POST /api/imports/mapping-profiles":       {Action: "SAVE", Category: "IMPORTS", EntityType: "csv_mapping_profile", Summary: "Saved CSV/XLSX mapping profile"},
	"DELETE /api/imports/mapping-profiles/:id": {Action: "DELETE", Category: "IMPORTS", EntityType: "csv_mapping_profile", Summary: "Deleted CSV/XLSX mapping profile"},
	"POST /api/imports/bank-statement/commit":  {Action: "IMPORT", Category: "IMPORTS", EntityType: "bank_statement", Summary: "Committed mapped bank statement import"},
	"POST /api/imports/coa/commit":             {Action: "IMPORT", Category: "IMPORTS", EntityType: "account", Summary: "Committed Chart of Accounts import"},
	"POST /api/imports/trial-balance/commit":   {Action: "IMPORT", Category: "IMPORTS", EntityType: "journal_entry", Summary: "Committed Opening Trial Balance import"},
	"POST /api/imports/counterparties/commit":  {Action: "IMPORT", Category: "IMPORTS", EntityType: "counterparty", Summary: "Committed contact list import"},

	// Chart of Accounts
	"POST /api/accounts":      {Action: "CREATE", Category: "ACCOUNTS", EntityType: "account", Summary: "Created chart account"},
	"PATCH /api/accounts/:id": {Action: "UPDATE", Category: "ACCOUNTS", EntityType: "account", Summary: "Updated chart account"},
	"DELETE /api/accounts/:id": {Action: "DELETE", Category: "ACCOUNTS", EntityType: "account", Summary: "Deleted chart account"},

	// Tax Rates
	"POST /api/tax-rates":      {Action: "CREATE", Category: "SETTINGS", EntityType: "tax_rate", Summary: "Created sales tax rate"},
	"PATCH /api/tax-rates/:id": {Action: "UPDATE", Category: "SETTINGS", EntityType: "tax_rate", Summary: "Updated sales tax rate"},
	"DELETE /api/tax-rates/:id": {Action: "DELETE", Category: "SETTINGS", EntityType: "tax_rate", Summary: "Deleted sales tax rate"},

	// General Ledger & Journal Entries
	"POST /api/journal-entries":                    {Action: "CREATE", Category: "JOURNAL", EntityType: "journal_entry", Summary: "Created manual journal entry"},
	"POST /api/journal-entries/year-end-close":     {Action: "YEAR_END_CLOSE", Category: "JOURNAL", EntityType: "journal_entry", Summary: "Executed fiscal year-end close"},
	"POST /api/journal-entries/post-auto-reversals": {Action: "POST_REVERSALS", Category: "JOURNAL", EntityType: "journal_entry", Summary: "Posted due auto-reversals"},
	"PATCH /api/journal-entries/:id":               {Action: "UPDATE", Category: "JOURNAL", EntityType: "journal_entry", Summary: "Updated manual journal entry"},
	"POST /api/journal-entries/:id/void":           {Action: "VOID", Category: "JOURNAL", EntityType: "journal_entry", Summary: "Voided manual journal entry"},
	"POST /api/journal-entries/:id/reverse":        {Action: "REVERSE", Category: "JOURNAL", EntityType: "journal_entry", Summary: "Reversed manual journal entry"},

	// Automated Bank Rules
	"POST /api/rules":           {Action: "CREATE", Category: "RULES", EntityType: "rule", Summary: "Created bank rule"},
	"PATCH /api/rules/:id":      {Action: "UPDATE", Category: "RULES", EntityType: "rule", Summary: "Updated bank rule"},
	"DELETE /api/rules/:id":     {Action: "DELETE", Category: "RULES", EntityType: "rule", Summary: "Deleted bank rule"},
	"POST /api/rules/reorder":   {Action: "REORDER", Category: "RULES", EntityType: "rule", Summary: "Reordered bank rules"},
	"POST /api/rules/apply-all": {Action: "APPLY_RULES", Category: "RULES", EntityType: "rule", Summary: "Applied bank rules to ledger"},

	// Invoicing & Receivable Matching
	"POST /api/invoices":                    {Action: "CREATE", Category: "INVOICES", EntityType: "invoice", Summary: "Created invoice"},
	"PATCH /api/invoices/:id":               {Action: "UPDATE", Category: "INVOICES", EntityType: "invoice", Summary: "Updated invoice"},
	"DELETE /api/invoices/:id":              {Action: "DELETE", Category: "INVOICES", EntityType: "invoice", Summary: "Deleted invoice"},
	"POST /api/invoices/:id/match-payment":  {Action: "MATCH_PAYMENT", Category: "INVOICES", EntityType: "invoice", Summary: "Matched payment to invoice"},
	"POST /api/invoices/:id/pay-cash":       {Action: "PAY_CASH", Category: "INVOICES", EntityType: "invoice", Summary: "Marked invoice paid in cash"},
	"POST /api/invoices/:id/unmatch-payment": {Action: "UNMATCH_PAYMENT", Category: "INVOICES", EntityType: "invoice", Summary: "Unmatched invoice payment"},
	"POST /api/invoices/:id/credit-memo":    {Action: "CREDIT_MEMO", Category: "INVOICES", EntityType: "invoice", Summary: "Issued credit memo for invoice"},
	"POST /api/invoices/:id/write-off":      {Action: "WRITE_OFF", Category: "INVOICES", EntityType: "invoice", Summary: "Wrote off invoice bad debt"},

	// Counterparties & Retainers
	"POST /api/vendors":           {Action: "CREATE", Category: "COUNTERPARTIES", EntityType: "vendor", Summary: "Created vendor"},
	"PUT /api/vendors/:id":        {Action: "UPDATE", Category: "COUNTERPARTIES", EntityType: "vendor", Summary: "Updated vendor"},
	"PATCH /api/vendors/:id":      {Action: "UPDATE", Category: "COUNTERPARTIES", EntityType: "vendor", Summary: "Updated vendor"},
	"POST /api/vendors/:id/w9":    {Action: "UPLOAD_W9", Category: "COUNTERPARTIES", EntityType: "vendor", Summary: "Uploaded vendor W-9 document"},
	"DELETE /api/vendors/:id":     {Action: "DELETE", Category: "COUNTERPARTIES", EntityType: "vendor", Summary: "Deleted vendor"},
	"POST /api/customers":         {Action: "CREATE", Category: "COUNTERPARTIES", EntityType: "customer", Summary: "Created customer"},
	"PUT /api/customers/:id":      {Action: "UPDATE", Category: "COUNTERPARTIES", EntityType: "customer", Summary: "Updated customer"},
	"PATCH /api/customers/:id":    {Action: "UPDATE", Category: "COUNTERPARTIES", EntityType: "customer", Summary: "Updated customer"},
	"DELETE /api/customers/:id":   {Action: "DELETE", Category: "COUNTERPARTIES", EntityType: "customer", Summary: "Deleted customer"},
	"POST /api/counterparties/sync": {Action: "SYNC", Category: "COUNTERPARTIES", EntityType: "counterparty", Summary: "Synced counterparties from history"},
	"POST /api/retainers":         {Action: "CREATE", Category: "COUNTERPARTIES", EntityType: "retainer", Summary: "Created customer retainer"},
	"POST /api/retainers/:id/apply": {Action: "APPLY_RETAINER", Category: "COUNTERPARTIES", EntityType: "retainer", Summary: "Applied customer retainer to invoice"},
	"POST /api/retainers/:id/void": {Action: "VOID", Category: "COUNTERPARTIES", EntityType: "retainer", Summary: "Voided customer retainer"},

	// A/P Bill Pay Runs
	"POST /api/bill-payments":          {Action: "CREATE", Category: "BILL_PAY", EntityType: "bill_payment", Summary: "Created bill payment run"},
	"POST /api/bill-payments/:id/void": {Action: "VOID", Category: "BILL_PAY", EntityType: "bill_payment", Summary: "Voided bill payment"},

	// Accrual Schedules
	"POST /api/accruals":                    {Action: "CREATE", Category: "ACCRUALS", EntityType: "accrual", Summary: "Created accrual schedule"},
	"POST /api/accruals/post-due":           {Action: "POST_DUE", Category: "ACCRUALS", EntityType: "accrual", Summary: "Posted due accrual entries"},
	"POST /api/accruals/:id/cancel":         {Action: "CANCEL", Category: "ACCRUALS", EntityType: "accrual", Summary: "Cancelled accrual schedule"},
	"POST /api/accruals/lines/:lineId/reverse": {Action: "REVERSE", Category: "ACCRUALS", EntityType: "accrual_line", Summary: "Reversed accrual period recognition"},

	// Fixed Assets
	"POST /api/fixed-assets":                             {Action: "CREATE", Category: "FIXED_ASSETS", EntityType: "fixed_asset", Summary: "Created fixed asset"},
	"PATCH /api/fixed-assets/:id":                        {Action: "UPDATE", Category: "FIXED_ASSETS", EntityType: "fixed_asset", Summary: "Updated fixed asset"},
	"DELETE /api/fixed-assets/:id":                       {Action: "DELETE", Category: "FIXED_ASSETS", EntityType: "fixed_asset", Summary: "Deleted fixed asset"},
	"POST /api/fixed-assets/post-depreciation":           {Action: "POST_DEPRECIATION", Category: "FIXED_ASSETS", EntityType: "fixed_asset", Summary: "Posted monthly asset depreciation"},
	"POST /api/fixed-assets/depreciation/:entryId/reverse": {Action: "REVERSE", Category: "FIXED_ASSETS", EntityType: "depreciation_entry", Summary: "Reversed depreciation entry"},
	"POST /api/fixed-assets/:id/dispose":                 {Action: "DISPOSE", Category: "FIXED_ASSETS", EntityType: "fixed_asset", Summary: "Disposed fixed asset"},

	// Loans
	"POST /api/loans":                    {Action: "CREATE", Category: "LOANS", EntityType: "loan", Summary: "Created loan account"},
	"PATCH /api/loans/:id":               {Action: "UPDATE", Category: "LOANS", EntityType: "loan", Summary: "Updated loan account"},
	"POST /api/loans/:id/payoff":         {Action: "PAYOFF_LOAN", Category: "LOANS", EntityType: "loan", Summary: "Recorded early loan payoff"},
	"POST /api/loans/lines/:lineId/pay":  {Action: "PAY_LOAN", Category: "LOANS", EntityType: "loan_line", Summary: "Recorded loan payment"},
	"POST /api/loans/lines/:lineId/reverse": {Action: "REVERSE", Category: "LOANS", EntityType: "loan_line", Summary: "Reversed loan payment"},
	"DELETE /api/loans/:id":              {Action: "DELETE", Category: "LOANS", EntityType: "loan", Summary: "Deleted loan account"},

	// Recurring Templates
	"POST /api/recurring":         {Action: "CREATE", Category: "JOURNAL", EntityType: "recurring_template", Summary: "Created recurring template"},
	"PATCH /api/recurring/:id":    {Action: "UPDATE", Category: "JOURNAL", EntityType: "recurring_template", Summary: "Updated recurring template"},
	"DELETE /api/recurring/:id":   {Action: "DELETE", Category: "JOURNAL", EntityType: "recurring_template", Summary: "Deleted recurring template"},
	"POST /api/recurring/run-due": {Action: "RUN_DUE", Category: "JOURNAL", EntityType: "recurring_template", Summary: "Executed due recurring templates"},

	// Global Settings
	"POST /api/settings": {Action: "SETTINGS", Category: "SETTINGS", EntityType: "settings", Summary: "Updated application settings"},

	// Review Queue
	"POST /api/review-queue/resolve":          {Action: "RESOLVE", Category: "REVIEW_QUEUE", EntityType: "review_queue", Summary: "Resolved review queue items"},
	"POST /api/review-queue/batch-categorize": {Action: "BATCH_CATEGORIZE", Category: "REVIEW_QUEUE", EntityType: "review_queue", Summary: "Batch categorized review queue items"},

	// Item Exclusions, Deletions & Restorations
	"POST /api/items/exclude":          {Action: "EXCLUDE", Category: "REVIEW_QUEUE", EntityType: "item", Summary: "Excluded item from books"},
	"POST /api/items/exclude-bulk":     {Action: "EXCLUDE", Category: "REVIEW_QUEUE", EntityType: "item", Summary: "Excluded items in bulk"},
	"POST /api/items/restore":          {Action: "RESTORE", Category: "REVIEW_QUEUE", EntityType: "item", Summary: "Restored excluded item"},
	"POST /api/items/restore-bulk":     {Action: "RESTORE", Category: "REVIEW_QUEUE", EntityType: "item", Summary: "Restored excluded items in bulk"},
	"POST /api/items/delete-bulk":      {Action: "DELETE", Category: "REVIEW_QUEUE", EntityType: "item", Summary: "Moved items to deleted queue"},
	"POST /api/items/restore-deleted":  {Action: "RESTORE", Category: "REVIEW_QUEUE", EntityType: "item", Summary: "Restored deleted items"},
	"POST /api/items/move-to-excluded": {Action: "EXCLUDE", Category: "REVIEW_QUEUE", EntityType: "item", Summary: "Moved deleted items to excluded"},
	"POST /api/items/delete-permanent": {Action: "DELETE_PERMANENT", Category: "REVIEW_QUEUE", EntityType: "item", Summary: "Permanently deleted items"},

	// Bank Transactions
	"POST /api/transactions":       {Action: "CREATE", Category: "TRANSACTIONS", EntityType: "transaction", Summary: "Created bank transaction"},
	"PATCH /api/transactions/:id":  {Action: "UPDATE", Category: "TRANSACTIONS", EntityType: "transaction", Summary: "Updated bank transaction"},
	"DELETE /api/transactions/:id": {Action: "DELETE", Category: "TRANSACTIONS", EntityType: "transaction", Summary: "Deleted bank transaction"},

	// Expenses & Receipts
	"POST /api/expenses":             {Action: "CREATE", Category: "EXPENSES", EntityType: "expense", Summary: "Created expense"},
	"POST /api/expenses/merge":       {Action: "MERGE", Category: "EXPENSES", EntityType: "expense", Summary: "Merged expenses"},
	"PATCH /api/expenses/:id":        {Action: "UPDATE", Category: "EXPENSES", EntityType: "expense", Summary: "Updated expense"},
	"DELETE /api/expenses/:id":       {Action: "DELETE", Category: "EXPENSES", EntityType: "expense", Summary: "Deleted expense"},
	"POST /api/expenses/:id/split":   {Action: "SPLIT", Category: "EXPENSES", EntityType: "expense", Summary: "Split expense"},
	"POST /api/expenses/:id/receipt": {Action: "UPLOAD_RECEIPT", Category: "EXPENSES", EntityType: "receipt", Summary: "Uploaded receipt to expense"},
	"DELETE /api/receipts/:id":       {Action: "DELETE", Category: "EXPENSES", EntityType: "receipt", Summary: "Deleted receipt"},
	"PATCH /api/expenses/:id/cash":   {Action: "MARK_CASH", Category: "EXPENSES", EntityType: "expense", Summary: "Marked expense as cash"},
	"PATCH /api/reconciliation/cash/:id": {Action: "MARK_CASH", Category: "EXPENSES", EntityType: "expense", Summary: "Marked expense as cash"},

	// Reconciliation
	"POST /api/reconciliation/run":                    {Action: "RECONCILE", Category: "RECONCILIATION", EntityType: "reconciliation", Summary: "Triggered auto-reconciliation"},
	"POST /api/reconciliation/link":                   {Action: "LINK", Category: "RECONCILIATION", EntityType: "reconciliation", Summary: "Linked expense to bank transaction"},
	"POST /api/reconciliation/link-expense-invoice":   {Action: "LINK", Category: "RECONCILIATION", EntityType: "reconciliation", Summary: "Linked expense to invoice"},
	"POST /api/reconciliation/unlink-expense-invoice": {Action: "UNLINK", Category: "RECONCILIATION", EntityType: "reconciliation", Summary: "Unlinked expense from invoice"},
	"POST /api/reconciliation/create-and-link":        {Action: "LINK", Category: "RECONCILIATION", EntityType: "reconciliation", Summary: "Created and linked reconciliation record"},
	"POST /api/reconciliation/unlink":                 {Action: "UNLINK", Category: "RECONCILIATION", EntityType: "reconciliation", Summary: "Unlinked expense from bank transaction"},
	"POST /api/reconciliation/pair-transfer":          {Action: "PAIR_TRANSFER", Category: "RECONCILIATION", EntityType: "transaction", Summary: "Paired inter-account transfer"},
	"POST /api/statements/:id/reconcile":              {Action: "RECONCILE", Category: "RECONCILIATION", EntityType: "statement", Summary: "Finished statement reconciliation"},
	"POST /api/reconciliations":                       {Action: "RECONCILE", Category: "RECONCILIATION", EntityType: "statement_reconciliation", Summary: "Saved statement reconciliation"},
	"POST /api/reconciliations/:id/reopen":            {Action: "REOPEN", Category: "RECONCILIATION", EntityType: "statement_reconciliation", Summary: "Reopened statement reconciliation"},
	"POST /api/reconciliation/settle-clearing":        {Action: "SETTLE_CLEARING", Category: "RECONCILIATION", EntityType: "reconciliation", Summary: "Settled processor clearing"},

	// System Backup & Demo Controls
	"POST /api/system/backup/restore": {Action: "BACKUP_RESTORE", Category: "SYSTEM", EntityType: "system", Summary: "Restored full system backup"},
	"POST /api/demo/seed":             {Action: "DEMO_SEED", Category: "DEMO", EntityType: "demo", Summary: "Seeded demo dataset"},
	"POST /api/demo/reset":            {Action: "DEMO_RESET", Category: "DEMO", EntityType: "demo", Summary: "Reset demo dataset"},
	"POST /api/demo/remove":           {Action: "DEMO_REMOVE", Category: "DEMO", EntityType: "demo", Summary: "Removed demo dataset"},

	// Database Snapshots & Audit Undo
	"POST /api/snapshots":             {Action: "CREATE_SNAPSHOT", Category: "SNAPSHOTS", EntityType: "snapshot", Summary: "Created manual database snapshot"},
	"POST /api/snapshots/:id/restore": {Action: "RESTORE_SNAPSHOT", Category: "SNAPSHOTS", EntityType: "snapshot", Summary: "Restored database snapshot"},
	"DELETE /api/snapshots/:id":       {Action: "DELETE_SNAPSHOT", Category: "SNAPSHOTS", EntityType: "snapshot", Summary: "Deleted database snapshot"},
	"PATCH /api/snapshots/config":     {Action: "UPDATE_SNAPSHOT_CONFIG", Category: "SNAPSHOTS", EntityType: "snapshot_config", Summary: "Updated snapshot schedule settings"},
	"POST /api/audit-logs/:id/undo":   {Action: "UNDO", Category: "SYSTEM", EntityType: "audit_log", Summary: "Undid audit log action"},
}

var sensitiveKeys = map[string]bool{
	"password":      true,
	"pass":          true,
	"token":         true,
	"secret":        true,
	"apikey":        true,
	"api_key":       true,
	"authorization": true,
	"privatekey":    true,
	"private_key":   true,
}

// AuditGateway intercepts all user-initiated mutating API requests under /api
// before they reach route handlers, and persists an ActivityAuditLog record.
func AuditGateway() fiber.Handler {
	return func(c fiber.Ctx) error {
		method := strings.ToUpper(c.Method())
		if method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions {
			return c.Next()
		}

		reqPath := c.Path()
		if skipPreviewRoutes[method+" "+reqPath] {
			return c.Next()
		}

		start := time.Now()
		actor := strings.TrimSpace(c.Get("X-Actor"))
		if actor == "" {
			actor = "User"
		}
		ipAddress := c.IP()

		auditCtx := &AuditContext{
			Metadata: make(map[string]interface{}),
		}
		c.Locals(auditLocalsKey, auditCtx)

		reqBodyText, parsedReq := captureRequestPayload(c)
		undoPlan := captureBeforeSnapshot(method, reqPath, parsedReq)

		err := c.Next()

		routePattern := reqPath
		if r := c.Route(); r != nil && r.Path != "" {
			routePattern = r.Path
		}
		// Skip if matched route is an explicitly skipped preview route
		if skipPreviewRoutes[method+" "+routePattern] {
			return err
		}

		statusCode := c.Response().StatusCode()
		if err != nil {
			var fiberErr *fiber.Error
			if errors.As(err, &fiberErr) {
				statusCode = fiberErr.Code
			} else if statusCode < 400 {
				statusCode = fiber.StatusInternalServerError
			}
		}
		if statusCode == 0 {
			statusCode = http.StatusOK
		}

		outcome := "SUCCESS"
		if statusCode >= 400 || err != nil {
			outcome = "FAILED"
		}

		durationMs := time.Since(start).Milliseconds()

		respBodyText, parsedResp := captureResponsePayload(c, err)

		spec := classifyRoute(method, routePattern, reqPath)

		action := firstNonEmpty(auditCtx.Action, spec.Action)
		category := firstNonEmpty(auditCtx.Category, spec.Category)
		entityType := firstNonEmpty(auditCtx.EntityType, spec.EntityType)
		entityID := firstNonEmpty(auditCtx.EntityID, extractEntityID(c, parsedReq, parsedResp))
		summary := firstNonEmpty(auditCtx.Summary, buildSummary(spec.Summary, entityID, parsedReq, parsedResp, outcome, statusCode))

		var metadataJSON string
		if len(auditCtx.Metadata) > 0 {
			if rawMeta, marshalErr := json.Marshal(auditCtx.Metadata); marshalErr == nil {
				metadataJSON = string(rawMeta)
			}
		}

		undoable := false
		if outcome == "SUCCESS" && undoPlan.UndoStrategy != "" {
			if undoPlan.UndoStrategy == "DELETE_CREATED" {
				undoable = entityID != ""
			} else {
				undoable = undoPlan.BeforeSnapshotJSON != ""
			}
		}

		entry := models.ActivityAuditLog{
			Action:             action,
			Category:           category,
			EntityType:         entityType,
			EntityID:           entityID,
			Summary:            truncateString(summary, 512),
			Method:             method,
			Path:               truncateString(reqPath, 255),
			RoutePattern:       truncateString(routePattern, 255),
			StatusCode:         statusCode,
			Outcome:            outcome,
			DurationMs:         durationMs,
			Actor:              truncateString(actor, 128),
			IPAddress:          truncateString(ipAddress, 64),
			RequestBody:        reqBodyText,
			ResponseBody:       respBodyText,
			MetadataJSON:       metadataJSON,
			Undoable:           undoable,
			UndoStrategy:       undoPlan.UndoStrategy,
			BeforeSnapshotJSON: undoPlan.BeforeSnapshotJSON,
		}

		if db.DB != nil && db.DB.Migrator().HasTable(&models.ActivityAuditLog{}) {
			if createErr := db.DB.Create(&entry).Error; createErr != nil {
				log.Printf("AuditGateway: failed to persist activity audit log: %v", createErr)
			} else {
				if entry.Action == "UNDO" {
					if undoneID, ok := auditCtx.Metadata["undoneAuditLogId"].(uint); ok && undoneID > 0 {
						db.DB.Model(&models.ActivityAuditLog{}).Where("id = ?", undoneID).Update("undo_audit_log_id", entry.ID)
					}
				}
				events.Broadcast("AUDIT_LOG_CREATED", fiber.Map{
					"id":       entry.ID,
					"action":   entry.Action,
					"category": entry.Category,
					"outcome":  entry.Outcome,
					"summary":  entry.Summary,
				})
			}
		}

		return err
	}
}

func captureRequestPayload(c fiber.Ctx) (string, map[string]interface{}) {
	ct := strings.ToLower(c.Get("Content-Type"))
	if strings.Contains(ct, "multipart/form-data") {
		form, err := c.MultipartForm()
		if err != nil || form == nil {
			return `{"multipart":true}`, nil
		}
		var files []interface{}
		fieldKeys := make([]string, 0, len(form.File))
		for k := range form.File {
			fieldKeys = append(fieldKeys, k)
		}
		sort.Strings(fieldKeys)
		for _, k := range fieldKeys {
			for _, fh := range form.File[k] {
				if fh != nil {
					files = append(files, map[string]interface{}{
						"field":    k,
						"filename": fh.Filename,
						"size":     fh.Size,
					})
				}
			}
		}
		fields := map[string]interface{}{}
		for k, vals := range form.Value {
			if sensitiveKeys[strings.ToLower(k)] {
				fields[k] = "[REDACTED]"
			} else if len(vals) == 1 {
				fields[k] = vals[0]
			} else if len(vals) > 1 {
				fields[k] = vals
			}
		}
		meta := map[string]interface{}{
			"multipart": true,
			"files":     files,
			"fields":    fields,
		}
		raw, _ := json.Marshal(meta)
		return truncateString(string(raw), maxRequestBodyBytes), meta
	}

	rawBody := c.Body()
	if len(rawBody) == 0 {
		return "", nil
	}

	var parsed map[string]interface{}
	if err := json.Unmarshal(rawBody, &parsed); err == nil {
		redactMapInPlace(parsed)
		sanitized, marshalErr := json.Marshal(parsed)
		if marshalErr == nil {
			return truncateBody(sanitized, maxRequestBodyBytes), parsed
		}
	}

	var parsedSlice []interface{}
	if err := json.Unmarshal(rawBody, &parsedSlice); err == nil {
		redactSliceInPlace(parsedSlice)
		sanitized, marshalErr := json.Marshal(parsedSlice)
		if marshalErr == nil {
			return truncateBody(sanitized, maxRequestBodyBytes), nil
		}
	}

	return truncateBody(rawBody, maxRequestBodyBytes), nil
}

func captureResponsePayload(c fiber.Ctx, handlerErr error) (string, map[string]interface{}) {
	if handlerErr != nil && len(c.Response().Body()) == 0 {
		errObj := map[string]interface{}{"error": handlerErr.Error()}
		raw, _ := json.Marshal(errObj)
		return string(raw), errObj
	}

	ct := strings.ToLower(string(c.Response().Header.ContentType()))
	if ct != "" && !strings.Contains(ct, "json") && !strings.Contains(ct, "text") {
		return "", nil
	}

	body := c.Response().Body()
	if len(body) == 0 {
		return "", nil
	}

	var parsed map[string]interface{}
	if err := json.Unmarshal(body, &parsed); err == nil {
		return truncateBody(body, maxResponseBodyBytes), parsed
	}
	return truncateBody(body, maxResponseBodyBytes), nil
}

func redactMapInPlace(m map[string]interface{}) {
	for k, v := range m {
		if sensitiveKeys[strings.ToLower(k)] {
			m[k] = "[REDACTED]"
			continue
		}
		switch typed := v.(type) {
		case map[string]interface{}:
			redactMapInPlace(typed)
		case []interface{}:
			redactSliceInPlace(typed)
		}
	}
}

func redactSliceInPlace(s []interface{}) {
	for _, item := range s {
		switch typed := item.(type) {
		case map[string]interface{}:
			redactMapInPlace(typed)
		case []interface{}:
			redactSliceInPlace(typed)
		}
	}
}

func classifyRoute(method, routePattern, reqPath string) routeAuditSpec {
	if spec, ok := routeAuditRegistry[method+" "+routePattern]; ok {
		return spec
	}
	if spec, ok := routeAuditRegistry[method+" "+reqPath]; ok {
		return spec
	}

	action := "CREATE"
	switch method {
	case http.MethodPut, http.MethodPatch:
		action = "UPDATE"
	case http.MethodDelete:
		action = "DELETE"
	}

	segment := extractCategorySegment(reqPath)
	category := strings.ToUpper(strings.ReplaceAll(segment, "-", "_"))
	if category == "" {
		category = "SYSTEM"
	}
	entityType := strings.TrimSuffix(strings.ToLower(strings.ReplaceAll(segment, "-", "_")), "s")
	if entityType == "" {
		entityType = "record"
	}

	return routeAuditSpec{
		Action:     action,
		Category:   category,
		EntityType: entityType,
		Summary:    fmt.Sprintf("%s %s", method, reqPath),
	}
}

func extractCategorySegment(reqPath string) string {
	trimmed := strings.TrimPrefix(reqPath, "/api/")
	trimmed = strings.TrimPrefix(trimmed, "/")
	if trimmed == "" {
		return ""
	}
	parts := strings.Split(trimmed, "/")
	return parts[0]
}

func extractEntityID(c fiber.Ctx, parsedReq, parsedResp map[string]interface{}) string {
	for _, param := range []string{"id", "lineId"} {
		if v := strings.TrimSpace(c.Params(param)); v != "" {
			return v
		}
	}

	if parsedReq != nil {
		if items, ok := parsedReq["items"].([]interface{}); ok && len(items) > 0 {
			return fmt.Sprintf("bulk:%d", len(items))
		}
		var bulkCount int
		for _, k := range []string{"transactionIds", "expenseIds", "invoiceIds"} {
			if arr, ok := parsedReq[k].([]interface{}); ok {
				bulkCount += len(arr)
			}
		}
		if bulkCount > 0 {
			return fmt.Sprintf("bulk:%d", bulkCount)
		}
		for _, k := range []string{"itemId", "id", "expenseId", "transactionId", "invoiceId"} {
			if idStr := stringifyID(parsedReq[k]); idStr != "" {
				return idStr
			}
		}
	}

	if parsedResp != nil {
		if idStr := stringifyID(parsedResp["id"]); idStr != "" {
			return idStr
		}
		for _, nestedKey := range []string{"expense", "transaction", "invoice", "account", "rule", "vendor", "customer", "retainer", "journalEntry", "billPayment", "accrual", "fixedAsset", "loan"} {
			if nested, ok := parsedResp[nestedKey].(map[string]interface{}); ok {
				if idStr := stringifyID(nested["id"]); idStr != "" {
					return idStr
				}
			}
		}
	}

	return ""
}

func stringifyID(v interface{}) string {
	switch val := v.(type) {
	case float64:
		if val > 0 {
			return strconv.FormatInt(int64(val), 10)
		}
	case int:
		if val > 0 {
			return strconv.Itoa(val)
		}
	case int64:
		if val > 0 {
			return strconv.FormatInt(val, 10)
		}
	case string:
		if strings.TrimSpace(val) != "" {
			return strings.TrimSpace(val)
		}
	}
	return ""
}

func buildSummary(baseSummary, entityID string, parsedReq, parsedResp map[string]interface{}, outcome string, statusCode int) string {
	summary := baseSummary

	if entityID != "" && !strings.HasPrefix(entityID, "bulk:") {
		summary = fmt.Sprintf("%s #%s", summary, entityID)
	} else if strings.HasPrefix(entityID, "bulk:") {
		countStr := strings.TrimPrefix(entityID, "bulk:")
		summary = fmt.Sprintf("%s (%s item(s))", summary, countStr)
	}

	if parsedReq != nil {
		if reason, ok := parsedReq["reason"].(string); ok && strings.TrimSpace(reason) != "" {
			summary = fmt.Sprintf("%s [%s]", summary, strings.TrimSpace(reason))
		}
		if files, ok := parsedReq["files"].([]interface{}); ok && len(files) > 0 {
			if first, ok := files[0].(map[string]interface{}); ok {
				if name, ok := first["filename"].(string); ok && name != "" {
					summary = fmt.Sprintf("%s: %s", summary, name)
				}
			}
		}
	}

	if outcome == "FAILED" {
		if parsedResp != nil {
			if errMsg, ok := parsedResp["error"].(string); ok && strings.TrimSpace(errMsg) != "" {
				summary = fmt.Sprintf("%s — failed (%d: %s)", summary, statusCode, strings.TrimSpace(errMsg))
				return summary
			}
		}
		summary = fmt.Sprintf("%s — failed (%d)", summary, statusCode)
	}

	return summary
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func truncateBody(b []byte, maxBytes int) string {
	if len(b) <= maxBytes {
		return string(b)
	}
	const suffix = "...[truncated]"
	limit := maxBytes - len(suffix)
	if limit < 0 {
		limit = 0
	}
	return string(b[:limit]) + suffix
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
