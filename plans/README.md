# Local Autonomous Hermes Workflow (Qwen 3.8 27B)

This folder + `scripts/run_hermes_plan.sh` runs all **24 atomic Work Orders** (`01_A1` through `24_F3`) unattended through `hermes chat --oneshot`, opening a **brand-new fresh Hermes session for every Work Order** so Qwen 3.8 27B stays inside a tight context window with zero drift.

## Folder Layout
- `plans/GLOBAL_INVARIANTS.md` — Shared anti-hallucination rules injected into every session (Fiber v3 syntax, integer-cent `models.Money`, SQLite+Postgres DDL, canonical status enums, exact UI primitives, forbidden npm imports like `lucide-react`/`axios`/`recharts`, React 19 ESLint rules).
- `plans/work_orders/01_A1.md` … `24_F3.md` — 24 atomic, self-contained tasks covering Phases A–F.
- `plans/state/` *(gitignored)* — Tracks `completed.txt` (resumable progress) and per-attempt `logs/`.
- `scripts/run_hermes_plan.sh` — Autonomous orchestrator with independent build/test/lint verification gates, automatic self-healing retries on failure, atomic git commits on pass, and halt-on-hard-fail so errors never snowball.

---

## Quick Start

### 1. Create a Safe Feature Branch & Commit the Workflow Files
Keep your current `fix/responsive-ui` branch clean and run Qwen on a dedicated branch:
```bash
git checkout -b feat/v1-blueprint-remediation
git add .gitignore plans/ scripts/run_hermes_plan.sh
git commit -m "chore: add Qwen 3.8 27B Work Orders and autonomous Hermes runner"
```

### 2. Dry-Run Check
Preview all 24 Work Orders and their independent verification gates:
```bash
./scripts/run_hermes_plan.sh --dry-run
```

### 3. Smoke-Test One Small Work Order First (Recommended)
Run just `01_A1` first to verify your local Qwen model config, tool permissions, and turn budget:
```bash
./scripts/run_hermes_plan.sh --only 01_A1
```

### 4. "Set It and Forget It" Full Unattended Run
Wrap with macOS `caffeinate -i` so your Mac does not sleep mid-run:
```bash
caffeinate -i ./scripts/run_hermes_plan.sh
```
Because progress is saved to `plans/state/completed.txt` after every passing git commit, if you stop it (`Ctrl+C`) or hit a halt on e.g. `12_C2`, simply fix or inspect `plans/state/logs/12_C2_*` and re-run `./scripts/run_hermes_plan.sh` — it automatically skips already-completed Work Orders and resumes cleanly.

---

## Useful Options & Tuning
- **Pin a specific Hermes model/provider** (defaults to whatever Qwen 3.8 27B model is set in `~/.hermes/config.yaml`):
  ```bash
  HERMES_MODEL="qwen3.8:27b" HERMES_PROVIDER="ollama" caffeinate -i ./scripts/run_hermes_plan.sh
  ```
- **Run a single phase:**
  - Phase A: `./scripts/run_hermes_plan.sh --from 01_A1 --until 05_A5`
  - Phase B: `./scripts/run_hermes_plan.sh --from 06_B1 --until 10_B5`
  - Phase C: `./scripts/run_hermes_plan.sh --from 11_C1 --until 14_C4`
  - Phase D: `./scripts/run_hermes_plan.sh --from 15_D1 --until 19_D5`
  - Phase E: `./scripts/run_hermes_plan.sh --from 20_E1 --until 21_E2`
  - Phase F: `./scripts/run_hermes_plan.sh --from 22_F1 --until 24_F3`
- **Adjust local 27B timing/retries** (larger WOs like `06_B1`, `12_C2`, `15_D1` may benefit from more time on slower GPUs):
  ```bash
  caffeinate -i ./scripts/run_hermes_plan.sh --max-turns 60 --run-budget 2700 --retries 2
  ```
- **Watch live progress in another terminal:**
  ```bash
  ls -lt plans/state/logs/ | head
  tail -f "$(ls -t plans/state/logs/*_hermes.log | head -n 1)"
  ```
- **Roll back a bad commit & re-run that Work Order:**
  ```bash
  git reset --hard HEAD~1
  sed -i '' '/^06_B1$/d' plans/state/completed.txt
  ./scripts/run_hermes_plan.sh --only 06_B1
  ```
- **Optional completion/halt alert via `hermes send`:**
  ```bash
  HERMES_NOTIFY_TARGET="<your-configured-target>" caffeinate -i ./scripts/run_hermes_plan.sh
  ```
