#!/usr/bin/env bash
# ==============================================================================
# Autonomous "Set It and Forget It" Hermes CLI Work-Order Runner
# Target: reflex-tech-bookkeeping-app (Small Business v1 — 24 Atomic Work Orders)
# Compatible with macOS default Bash 3.2+ and Linux Bash 4+.
# ==============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
PLANS_DIR="$REPO_ROOT/plans"
INVARIANTS_FILE="$PLANS_DIR/GLOBAL_INVARIANTS.md"
WO_DIR="$PLANS_DIR/work_orders"
STATE_DIR="$PLANS_DIR/state"
COMPLETED_FILE="$STATE_DIR/completed.txt"
LOGS_DIR="$STATE_DIR/logs"

# Defaults (override via CLI flags or environment variables)
DRY_RUN=0
ONLY_WO=""
FROM_WO=""
UNTIL_WO=""
MAX_RETRIES="${HERMES_MAX_RETRIES:-2}"
MAX_TURNS="${HERMES_MAX_TURNS:-45}"
RUN_BUDGET="${HERMES_RUN_BUDGET:-1800}"
HERMES_MODEL="${HERMES_MODEL:-}"
HERMES_PROVIDER="${HERMES_PROVIDER:-}"
HERMES_REASONING="${HERMES_REASONING:-}"
HERMES_QUIET="${HERMES_QUIET:-0}"
HERMES_NOTIFY_TARGET="${HERMES_NOTIFY_TARGET:-}"
TARGET_BRANCH=""
ALLOW_DIRTY=0
NO_COMMIT=0
REVERT_ON_FAIL=0
RESET_STATE=0

usage() {
  cat <<'EOF'
Usage: ./scripts/run_hermes_plan.sh [options]

Autonomous Hermes CLI orchestrator that runs each Work Order (01_A1..24_F3) in a
brand-new fresh Hermes session, runs an independent build/test/lint verification
gate, auto-retries with exact error output on failure, commits on pass, and halts
immediately on hard failure so errors never snowball.

Options:
  --dry-run                List all Work Orders & verification commands without running Hermes
  --only <ID>              Run only one Work Order (e.g. --only 01_A1)
  --from <ID>              Start from Work Order ID (e.g. --from 06_B1)
  --until <ID>             Stop after Work Order ID (e.g. --until 05_A5)
  --branch <NAME>          Create/switch to git branch <NAME> before starting
  --retries <N>            Repair retries after initial attempt fails (default: 2)
  --max-turns <N>          Hermes --max-turns per attempt (default: 45)
  --run-budget <SECONDS>   Hermes --run-budget per attempt (default: 1800)
  --model <MODEL>          Optional Hermes --model override (default: ~/.hermes/config.yaml)
  --provider <PROVIDER>    Optional Hermes --provider override
  --reasoning <LEVEL>      Optional Hermes --reasoning override (none|low|medium|high|...)
  --quiet                  Pass -Q/--quiet to hermes chat
  --allow-dirty            Allow starting with uncommitted files in git working tree
  --no-commit              Do not auto-commit after each passing Work Order
  --revert-on-fail         Reset working tree back to HEAD if a Work Order exhausts all retries
  --reset-state            Clear plans/state/completed.txt before running
  -h, --help               Show this help

Environment Overrides:
  HERMES_MODEL, HERMES_PROVIDER, HERMES_REASONING, HERMES_MAX_TURNS,
  HERMES_RUN_BUDGET, HERMES_MAX_RETRIES, HERMES_QUIET, HERMES_NOTIFY_TARGET
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --dry-run)        DRY_RUN=1; shift ;;
    --only)           ONLY_WO="${2:-}"; shift 2 ;;
    --from)           FROM_WO="${2:-}"; shift 2 ;;
    --until)          UNTIL_WO="${2:-}"; shift 2 ;;
    --branch)         TARGET_BRANCH="${2:-}"; shift 2 ;;
    --retries)        MAX_RETRIES="${2:-2}"; shift 2 ;;
    --max-turns)      MAX_TURNS="${2:-45}"; shift 2 ;;
    --run-budget)     RUN_BUDGET="${2:-1800}"; shift 2 ;;
    --model)          HERMES_MODEL="${2:-}"; shift 2 ;;
    --provider)       HERMES_PROVIDER="${2:-}"; shift 2 ;;
    --reasoning)      HERMES_REASONING="${2:-}"; shift 2 ;;
    --quiet)          HERMES_QUIET=1; shift ;;
    --allow-dirty)    ALLOW_DIRTY=1; shift ;;
    --no-commit)      NO_COMMIT=1; shift ;;
    --revert-on-fail) REVERT_ON_FAIL=1; shift ;;
    --reset-state)    RESET_STATE=1; shift ;;
    -h|--help)        usage; exit 0 ;;
    *)
      echo "ERROR: Unknown argument: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

# Ordered list of all 24 Work Orders
ALL_WORK_ORDERS=(
  "01_A1" "02_A2" "03_A3" "04_A4" "05_A5"
  "06_B1" "07_B2" "08_B3" "09_B4" "10_B5"
  "11_C1" "12_C2" "13_C3" "14_C4"
  "15_D1" "16_D2" "17_D3" "18_D4" "19_D5"
  "20_E1" "21_E2"
  "22_F1" "23_F2" "24_F3"
)

# Exact independent verification gate for each Work Order (never trusts agent self-report)
verify_cmd_for_wo() {
  case "$1" in
    01_A1)
      echo '(cd backend && go build ./... && go vet ./... && go test -v -run "TestBillPayment|TestCustomerRetainer" ./controllers/... && go test -count=1 ./...) && ! grep -rn "\"category_id\"" backend/ --exclude="*_test.go"'
      ;;
    02_A2)
      echo '(cd backend && go build ./... && go vet ./... && go test -v -run "TestFITID_PerAccount|TestUpsertJournalEntry_RejectsImbalance" ./utils/... && go test -count=1 ./...)'
      ;;
    03_A3)
      echo '(cd backend && go build ./... && go vet ./... && go test -v -run "TestSnapshot|TestExport|TestBackup" ./controllers/... && go test -count=1 ./...)'
      ;;
    04_A4)
      echo '(cd backend && go build ./... && go vet ./... && go test -v -run "TestUpdateVendor|TestCounterparty" ./controllers/... && go test -count=1 ./...) && (cd frontend && npm run build) && ! grep -rn "is1099Vendor" frontend/src/'
      ;;
    05_A5)
      echo '(cd backend && go build ./... && go vet ./... && go test -v -run "TestUnmatchInvoicePayment|TestSettings" ./controllers/... && go test -count=1 ./...) && (cd frontend && npm run build)'
      ;;
    06_B1)
      echo '(cd backend && go build ./... && go vet ./... && go test -v -run "TestTaxRate|TestInvoice" ./controllers/... && go test -count=1 ./...) && (cd frontend && npm run build)'
      ;;
    07_B2)
      echo '(cd backend && go build ./... && go vet ./... && go test -v -run "TestAPBills|TestBillPayment|TestExpense" ./controllers/... && go test -count=1 ./...) && (cd frontend && npm run build)'
      ;;
    08_B3)
      echo '(cd backend && go build ./... && go vet ./... && go test -v -run "TestDocumentVault|TestUpload" ./controllers/... && go test -count=1 ./...) && (cd frontend && npm run build)'
      ;;
    09_B4)
      echo '(cd backend && go build ./... && go vet ./... && go test -v -run "TestRecurringTemplates" ./controllers/... && go test -count=1 ./...) && (cd frontend && npm run build)'
      ;;
    10_B5)
      echo '(cd backend && go build ./... && go vet ./... && go test -v ./utils/... -run "TestCalculate|TestGenerate|TestLoan|TestAccrual|TestDeprec" && go test -v -run "TestLoanPayoff|TestFixedAsset" ./controllers/... && go test -count=1 ./...) && (cd frontend && npm run build)'
      ;;
    11_C1)
      echo '(cd backend && go build ./... && go vet ./... && go test -v ./constants/... && go test -v -run "TestReadWriteXLSX|TestParseCsv|TestParseOfx" ./utils/... && go test -v -run "TestUploadFile" ./controllers/... && go test -count=1 ./...) && (cd frontend && npm run build)'
      ;;
    12_C2)
      echo '(cd backend && go build ./... && go vet ./... && go test -v -run "TestImportController" ./controllers/... && go test -count=1 ./...) && (cd frontend && npm run build)'
      ;;
    13_C3)
      echo '(cd backend && go build ./... && go vet ./... && go test -v -run "TestCustomerIncome|TestBalanceSheetAndCashFlow|TestReport" ./controllers/... && go test -count=1 ./...) && (cd frontend && npm run build)'
      ;;
    14_C4)
      echo '(cd backend && go build ./... && go vet ./... && go test -v -run "TestExports|TestExport" ./controllers/... && go test -count=1 ./...) && (cd frontend && npm run build)'
      ;;
    15_D1)
      echo '(cd frontend && npm run build && npx vitest run src/test/AccrualHubModal.test.tsx src/test/StatementReconcileModal.test.tsx src/test/WorkspacePage.test.tsx) && grep -q "StatementReconcileModal" frontend/src/pages/WorkspacePage.tsx && grep -q "AccrualHubModal" frontend/src/pages/WorkspacePage.tsx'
      ;;
    16_D2)
      echo '(cd frontend && npm run build && npx vitest run src/test/JournalEntriesTab.test.tsx)'
      ;;
    17_D3)
      echo '(cd backend && go build ./... && go vet ./... && go test -v -run "TestClosePreflight|TestExecuteYearEndClose" ./controllers/... && go test -count=1 ./...) && (cd frontend && npm run build && npx vitest run src/test/FiscalYearClose.test.tsx)'
      ;;
    18_D4)
      echo '(cd frontend && npm run build && npx vitest run src/test/WorkspacePage.test.tsx src/test/DetailDrawerPart1.test.tsx src/test/ResponsiveLayout.test.tsx)'
      ;;
    19_D5)
      echo '(cd frontend && npm run build && npx vitest run src/test/InvoicingModal.test.tsx src/test/VendorsCustomersModal.test.tsx)'
      ;;
    20_E1)
      echo '(cd backend && go build ./... && go vet ./... && go test -v -run "TestTransaction|TestReconcil" ./controllers/... && go test -count=1 ./...) && (cd frontend && npm run build)'
      ;;
    21_E2)
      echo '(cd backend && go build ./... && go vet ./... && go test -v -run "TestGetRecordAuditHistory|TestAuditLog" ./controllers/... && go test -count=1 ./...) && (cd frontend && npm run build && npx vitest run src/test/RecordAuditHistoryPanel.test.tsx)'
      ;;
    22_F1)
      echo '(cd frontend && npm run build && npm test -- --run)'
      ;;
    23_F2)
      echo '(cd frontend && npm run lint -- --max-warnings 0 && npm run build && npm test -- --run)'
      ;;
    24_F3)
      echo '(cd backend && go build ./... && go vet ./... && go test -count=1 ./...) && (cd file-processor && go build ./... && go vet ./... && go test -count=1 ./...) && (cd frontend && npm run lint -- --max-warnings 0 && npm run build && npm test -- --run) && ! grep -rn "\"category_id\"" backend/ --exclude="*_test.go" && ! grep -rn -E "\"review_status\":[[:space:]]*\"(MATCHED|CONFIRMED)\"" backend/ --exclude="*_test.go" && ! grep -rn "is1099Vendor" frontend/src/ && ! grep -rn -E "from ['\''\"](lucide-react|axios|recharts|react-router-dom)['\''\"]" frontend/src/ && grep -q "StatementReconcileModal" frontend/src/pages/WorkspacePage.tsx && grep -q "AccrualHubModal" frontend/src/pages/WorkspacePage.tsx'
      ;;
    *)
      echo ""
      ;;
  esac
}

wo_title() {
  local f="$WO_DIR/$1.md"
  if [ -f "$f" ]; then
    head -n 1 "$f" | sed 's/^# *//'
  else
    echo "$1"
  fi
}

is_completed() {
  local id="$1"
  [ -f "$COMPLETED_FILE" ] && grep -Fxq "$id" "$COMPLETED_FILE"
}

mark_completed() {
  local id="$1"
  mkdir -p "$STATE_DIR"
  if ! is_completed "$id"; then
    echo "$id" >> "$COMPLETED_FILE"
  fi
}

notify_user() {
  local msg="$1"
  if [ -n "$HERMES_NOTIFY_TARGET" ] && command -v hermes >/dev/null 2>&1; then
    hermes send "$HERMES_NOTIFY_TARGET" "$msg" >/dev/null 2>&1 || true
  fi
}

timestamp() {
  date +"%Y-%m-%d %H:%M:%S"
}

cd "$REPO_ROOT"

# Verify required files exist
if [ ! -f "$INVARIANTS_FILE" ]; then
  echo "ERROR: Missing $INVARIANTS_FILE" >&2
  exit 1
fi
for id in "${ALL_WORK_ORDERS[@]}"; do
  if [ ! -f "$WO_DIR/$id.md" ]; then
    echo "ERROR: Missing Work Order file $WO_DIR/$id.md" >&2
    exit 1
  fi
  if [ -z "$(verify_cmd_for_wo "$id")" ]; then
    echo "ERROR: Missing verification command mapping for $id" >&2
    exit 1
  fi
done

if [ "$DRY_RUN" -eq 0 ] && ! command -v hermes >/dev/null 2>&1; then
  echo "ERROR: 'hermes' CLI not found in PATH." >&2
  exit 1
fi

mkdir -p "$STATE_DIR" "$LOGS_DIR"
if [ "$RESET_STATE" -eq 1 ]; then
  rm -f "$COMPLETED_FILE"
  echo "[$(timestamp)] Cleared $COMPLETED_FILE"
fi
touch "$COMPLETED_FILE"

# Build filtered execution list
RUN_LIST=()
in_range=0
if [ -z "$FROM_WO" ]; then
  in_range=1
fi

for id in "${ALL_WORK_ORDERS[@]}"; do
  if [ -n "$ONLY_WO" ]; then
    if [ "$id" = "$ONLY_WO" ]; then
      RUN_LIST+=("$id")
    fi
    continue
  fi
  if [ "$id" = "$FROM_WO" ]; then
    in_range=1
  fi
  if [ "$in_range" -eq 1 ]; then
    RUN_LIST+=("$id")
  fi
  if [ -n "$UNTIL_WO" ] && [ "$id" = "$UNTIL_WO" ]; then
    break
  fi
done

if [ "${#RUN_LIST[@]}" -eq 0 ]; then
  echo "ERROR: No Work Orders matched filter (--only='$ONLY_WO' --from='$FROM_WO' --until='$UNTIL_WO')." >&2
  exit 2
fi

if [ "$DRY_RUN" -eq 1 ]; then
  echo "=== DRY RUN (${#RUN_LIST[@]} Work Orders) ==="
  echo "Repo:        $REPO_ROOT"
  echo "Max turns:   $MAX_TURNS | Run budget: ${RUN_BUDGET}s | Retries: $MAX_RETRIES"
  echo "Model:       ${HERMES_MODEL:-<hermes default>} | Provider: ${HERMES_PROVIDER:-<auto>}"
  echo ""
  for id in "${RUN_LIST[@]}"; do
    status="PENDING"
    if is_completed "$id"; then
      status="DONE"
    fi
    printf "  [%-7s] %-6s  %s\n" "$status" "$id" "$(wo_title "$id")"
    printf "            verify: %s\n" "$(verify_cmd_for_wo "$id")"
  done
  exit 0
fi

# Git safety & optional branch creation
if [ -n "$TARGET_BRANCH" ]; then
  if git show-ref --verify --quiet "refs/heads/$TARGET_BRANCH"; then
    git checkout "$TARGET_BRANCH"
  else
    git checkout -b "$TARGET_BRANCH"
  fi
fi

if [ "$ALLOW_DIRTY" -eq 0 ]; then
  dirty="$(git status --porcelain -- . ':!plans/state' ':!node_modules')"
  if [ -n "$dirty" ]; then
    echo "ERROR: Git working tree has uncommitted changes:" >&2
    echo "$dirty" >&2
    echo "" >&2
    echo "Commit your current changes first (recommended), or re-run with --allow-dirty." >&2
    exit 1
  fi
fi

trap 'echo ""; echo "[$(timestamp)] Interrupted. Resume anytime with: ./scripts/run_hermes_plan.sh"; exit 130' INT TERM

echo "=============================================================================="
echo "[$(timestamp)] Starting Autonomous Hermes Runner (${#RUN_LIST[@]} Work Orders)"
echo "Branch:      $(git rev-parse --abbrev-ref HEAD)"
echo "Max turns:   $MAX_TURNS | Run budget: ${RUN_BUDGET}s | Max retries: $MAX_RETRIES"
echo "Model:       ${HERMES_MODEL:-<hermes default>} | Provider: ${HERMES_PROVIDER:-<auto>}"
echo "Logs:        $LOGS_DIR"
echo "=============================================================================="

run_hermes_session() {
  local prompt_file="$1"
  local log_file="$2"

  local cmd=(
    hermes chat
    --oneshot
    --in "$REPO_ROOT"
    --query-file "$prompt_file"
    --yolo
    --accept-hooks
    --checkpoints
    --max-turns "$MAX_TURNS"
    --run-budget "$RUN_BUDGET"
  )
  if [ -n "$HERMES_MODEL" ]; then
    cmd+=(--model "$HERMES_MODEL")
  fi
  if [ -n "$HERMES_PROVIDER" ]; then
    cmd+=(--provider "$HERMES_PROVIDER")
  fi
  if [ -n "$HERMES_REASONING" ]; then
    cmd+=(--reasoning "$HERMES_REASONING")
  fi
  if [ "$HERMES_QUIET" -eq 1 ]; then
    cmd+=(--quiet)
  fi

  set +e
  "${cmd[@]}" 2>&1 | tee "$log_file"
  local rc="${PIPESTATUS[0]}"
  set -e
  return "$rc"
}

TOTAL_DONE=0
TOTAL_SKIPPED=0

for id in "${RUN_LIST[@]}"; do
  if is_completed "$id"; then
    echo "[$(timestamp)] SKIP $id (already recorded in $COMPLETED_FILE)"
    TOTAL_SKIPPED=$((TOTAL_SKIPPED + 1))
    continue
  fi

  title="$(wo_title "$id")"
  verify_cmd="$(verify_cmd_for_wo "$id")"
  wo_file="$WO_DIR/$id.md"
  passed=0
  last_verify_log=""
  last_failure_reason=""
  max_attempts=$((MAX_RETRIES + 1))

  echo ""
  echo "------------------------------------------------------------------------------"
  echo "[$(timestamp)] STARTING $id — $title"
  echo "------------------------------------------------------------------------------"

  attempt=1
  while [ "$attempt" -le "$max_attempts" ]; do
    stamp="$(date +"%Y%m%d_%H%M%S")"
    prompt_file="$STATE_DIR/prompt_${id}_attempt${attempt}.md"
    hermes_log="$LOGS_DIR/${id}_attempt${attempt}_${stamp}_hermes.log"
    verify_log="$LOGS_DIR/${id}_attempt${attempt}_${stamp}_verify.log"

    {
      echo "You are executing ONE atomic Work Order ($id) in $REPO_ROOT."
      echo "Start by reading ONLY the files listed under 'Read First' in the Work Order."
      echo "Apply ALL required code edits and tests, run the Work Order's Verification Command until it passes, and do NOT run git commit."
      echo ""
      cat "$INVARIANTS_FILE"
      echo ""
      echo "---"
      echo ""
      cat "$wo_file"
      if [ "$attempt" -gt 1 ]; then
        echo ""
        echo "---"
        echo ""
        echo "## REPAIR INSTRUCTIONS (Attempt $attempt of $max_attempts)"
        echo "Your previous attempt failed the automated external verification gate."
        echo "Reason: $last_failure_reason"
        echo ""
        echo "### Current git diff --stat:"
        echo '```'
        git diff --stat || true
        echo '```'
        echo ""
        echo "### Exact failing verification output (tail -n 180):"
        echo '```'
        if [ -n "$last_verify_log" ] && [ -f "$last_verify_log" ]; then
          tail -n 180 "$last_verify_log"
        fi
        echo '```'
        echo ""
        echo "Inspect the exact errors above, fix ONLY what is failing while obeying all Global Invariants, and re-run the Verification Command until it exits 0."
      fi
    } > "$prompt_file"

    echo "[$(timestamp)] [$id] Attempt $attempt/$max_attempts — launching fresh Hermes session..."
    set +e
    run_hermes_session "$prompt_file" "$hermes_log"
    hermes_rc=$?
    set -e
    rm -f "$prompt_file"

    echo "[$(timestamp)] [$id] Hermes exited with code $hermes_rc. Running independent verification gate..."

    # Guard against no-op sessions (except 24_F3 which is a pure verification + gitignored audit-log gate)
    changed_files="$(git status --porcelain -- . ':!plans/state' ':!node_modules')"
    if [ "$id" != "24_F3" ] && [ -z "$changed_files" ]; then
      echo "[$(timestamp)] [$id] FAIL: No repository files were modified during Attempt $attempt." | tee "$verify_log"
      last_verify_log="$verify_log"
      last_failure_reason="Zero files were created or modified. You MUST write the code and test changes specified in the Work Order."
      attempt=$((attempt + 1))
      continue
    fi

    set +e
    bash -o pipefail -c "$verify_cmd" >"$verify_log" 2>&1
    verify_rc=$?
    set -e

    if [ "$verify_rc" -eq 0 ]; then
      echo "[$(timestamp)] [$id] VERIFICATION PASSED (attempt $attempt)."
      passed=1
      break
    else
      echo "[$(timestamp)] [$id] VERIFICATION FAILED (exit $verify_rc). See: $verify_log"
      tail -n 40 "$verify_log" || true
      last_verify_log="$verify_log"
      last_failure_reason="External verification command exited with status $verify_rc."
      attempt=$((attempt + 1))
    fi
  done

  if [ "$passed" -ne 1 ]; then
    echo ""
    echo "=============================================================================="
    echo "[$(timestamp)] HALTED ON $id AFTER $max_attempts ATTEMPTS."
    echo "Last verify log: $last_verify_log"
    echo "Inspect git diff & logs, fix or adjust, then resume with:"
    echo "  ./scripts/run_hermes_plan.sh --from $id"
    echo "=============================================================================="
    if [ "$REVERT_ON_FAIL" -eq 1 ]; then
      echo "[$(timestamp)] --revert-on-fail set: reverting tracked changes to HEAD..."
      git checkout -- .
    fi
    notify_user "Hermes runner HALTED on $id ($title). Check $last_verify_log"
    exit 1
  fi

  if [ "$NO_COMMIT" -eq 0 ]; then
    git add -A -- . ':!plans/state' ':!node_modules'
    if ! git diff --cached --quiet; then
      git commit -m "wo($id): $title"
      echo "[$(timestamp)] [$id] Committed cleanly to git."
    else
      echo "[$(timestamp)] [$id] No tracked git diff to commit (e.g., gitignored AUDIT_RESULTS.md only)."
    fi
  fi

  mark_completed "$id"
  TOTAL_DONE=$((TOTAL_DONE + 1))
  echo "[$(timestamp)] COMPLETED $id ($TOTAL_DONE completed this run, $TOTAL_SKIPPED skipped)."
done

echo ""
echo "=============================================================================="
echo "[$(timestamp)] ALL REQUESTED WORK ORDERS COMPLETE!"
echo "Completed this run: $TOTAL_DONE | Previously completed (skipped): $TOTAL_SKIPPED"
echo "=============================================================================="
notify_user "Hermes runner FINISHED all ${#RUN_LIST[@]} requested Work Orders ($TOTAL_DONE newly completed)!"
