# AGENTS.md — AeroDrive AI Engineering Protocol (v2)

> Mandatory operating manual for ALL AI models working on **AeroDrive** (Planner/Reviewer: **Gemini Neon**; Fast Executor/Worker: **Gemini Helium**). Follow every rule literally. Zero shortcuts.

---

## 1. MANDATORY PRE-TASK READ ORDER (BEFORE ANY TASK)
Before answering, planning, or editing a single line of code, ALWAYS follow the Global Antigravity Rules (`GEMINI.md` / `user_global`), this `AGENTS.md`, and read these local/gitignored context files **if present** in exact order (skip gracefully and inspect `README.md` / `docs/` / source files directly if missing):
1. `@memory/PROJECT_MAP.md` (optional if untracked) — architecture, folder tree, and module boundaries.
2. `@memory/DO_NOT_BREAK.md` (optional if untracked) — non-negotiable security, RAM, DB isolation, and Telegram safety invariants.
3. `@memory/STATE.md` (optional if untracked) — active phase, roadmap, and immediate next tasks.
4. `@memory/FAILED_ATTEMPTS.md` (optional, when debugging or fixing bugs) — never retry an approach that already failed unless the root condition changed.

Conditional reads (optional if untracked — load ONLY what the task requires to minimize token burn):
- Editing UI ↔ Backend API, WebSocket events, or either SQLite DB? Read `@memory/CONTRACTS.md` (if present).
- Executing a delegated task as **Helium**? Read `@memory/CURRENT_TASK.md` (if present) and ONLY the exact files listed inside it.
- Deep architectural planning / diff review as **Neon**? Read ONLY the relevant numbered sections of `@BLUEPRINT.md` (if present).

## 1A. GRAPH-FIRST, LOW-TOKEN WORKFLOW (GRAPHIFY)
If `@graphify-out/GRAPH_REPORT.md` exists, check the knowledge graph first to minimize token burn (otherwise proceed directly with scoped grep/reads):
1. Skim `@graphify-out/GRAPH_REPORT.md` for subsystem boundaries and high-connectivity hubs ("god nodes").
2. Run targeted CLI queries against `graphify-out/graph.json`:
   - `graphify query "<question>"` — scoped subgraph instead of full-file reads.
   - `graphify explain "<Symbol>"` — callers, imports, and exact line references.
   - `graphify path "<A>" "<B>"` — trace how two modules connect before changing shared code.
3. Read raw source files ONLY for the exact paths/lines returned by Graphify or `memory/CURRENT_TASK.md`.
4. After major structural commits (new files, routes, or cross-module refactors), refresh `graphify-out/` so the graph stays accurate.

---

## 2. ROLE SPLIT (NEON PLANNER vs HELIUM WORKER)
- **Planner (Neon):**
  - Audits architecture against `BLUEPRINT.md`, updates `memory/CONTRACTS.md` BEFORE any cross-layer edit, and writes ONE self-contained micro-task into `memory/CURRENT_TASK.md` (exact target files, function signatures, edge cases, and exact verification command).
  - Reviews diffs after each task/phase and resolves multi-module bugs.
- **Worker (Helium):**
  - Reads `AGENTS.md`, the 3 core memory files, `memory/CURRENT_TASK.md`, and ONLY the target files named in `CURRENT_TASK.md`.
  - Implements strictly what is specified — no unrequested refactors, no extra abstractions, no speculative features, no unsolicited dependency additions.
  - Runs the exact verification commands before reporting completion.

---

## 3. BEFORE EDITING CODE (MANDATORY PRE-FLIGHT)
Before modifying any file, output a brief **3–5 bullet Pre-Flight Plan**:
- Exact file paths to be created or edited.
- 1-line purpose of each change.
- Explicit confirmation that **nothing in `memory/DO_NOT_BREAK.md` will be violated**.

---

## 4. STRICT CODE HYGIENE & TOKEN-SAVING LAWS
1. **Hard File-Size Cap (<= 300 lines max, target <= 250 lines):** No `.go`, `.ts`, `.tsx`, `.kt`, `.java`, or `.css` source file may exceed **300 lines**. Split by single responsibility before adding code.
2. **Contract-First Development:** Never change an HTTP route, JSON key, WebSocket event name, or SQLite column in `normal_vfs.db` or `vault_vfs.db` without updating `memory/CONTRACTS.md` in the same commit.
3. **Pure Go Core (`CGO_ENABLED=0` default):** Keep `backend/` 100% pure Go across Linux, Windows headless, and Android (`modernc.org/sqlite`, `hanwen/go-fuse/v2`, `klauspost/compress/zstd`). Isolate Windows WinFsp CGO strictly behind `//go:build windows && desktop_mount`.
4. **Zero Silent Failures:** Wrap every Go error with context (`fmt.Errorf("module.op: %w", err)`) and map to a documented error code in `memory/CONTRACTS.md`.
5. **Zero Hardcoded Secrets:** NEVER commit Telegram `api_id`, `api_hash`, bot tokens, session keys, or keystores anywhere in source code or repo configs.
6. **Mandatory Verification Before Done:**
   - Go edits: `cd backend && go vet ./... && go test -race ./...`
   - React/TS edits: `cd frontend && npx tsc -b --noEmit && npm run lint && npm run build`
   - Never claim a task is complete if any check fails.

---

## 5. AUTOMATIC POST-UPDATE MEMORY SYNC (WITHOUT BEING ASKED)
After EVERY code update, automatically synchronize memory files:
1. **`memory/STATE.md`** (MAX 40 lines): Mark completed task `[x]`, promote next active tasks.
2. **`memory/CHANGELOG.md`** (**Keep last 25 entries**): Prepend a concise 1–2 line entry at the top with date, task ID, and summary. Prune entries beyond #25.
3. **`memory/FEATURES_DONE.md`**: Append newly verified user-facing features here (do NOT bloat `DO_NOT_BREAK.md`).
4. **`memory/DO_NOT_BREAK.md`** (MAX 60 lines): Update ONLY if a new hard safety/security/RAM invariant is introduced.
5. **`memory/PROJECT_MAP.md`** (MAX 80 lines) / **`memory/DECISIONS.md`** / **`memory/CONTRACTS.md`**: Update immediately if structure, decisions, APIs, or schemas changed.
6. **`memory/CURRENT_TASK.md`**: Clear completed task or write the next handoff spec.

---

## 6. MANDATORY RESPONSE FOOTER
End EVERY code-update reply with this exact line:
`Memory synced: [comma-separated list of updated memory files].`

---

## Debugging, Lean Code & Verification Rules

- **Check `memory/FAILED_ATTEMPTS.md` first:** Never retry an approach that already failed unless the root condition changed.
- **Root-Cause First (No Guessing):** Read the full error/stack trace and `git diff`. Before editing a buggy function, grep every caller across the repo so you fix the root cause once in shared code instead of patching one caller.
- **6-Rung Solution Ladder:** Stop at the first option that fully works: (1) Skip unrequested flexibility -> (2) Reuse existing codebase helper/component -> (3) Use stdlib/platform feature (house UI components still beat raw native widgets) -> (4) Use an already-installed dependency -> (5) Write a clear one-liner -> (6) Minimum readable code. Never add a new package for a few lines.
- **Single-Variable Fixes:** Test one hypothesis at a time with the smallest scoped diff. If a fix fails, revert it and log why in `memory/FAILED_ATTEMPTS.md` instead of stacking edits.
- **Verification Iron Law:** Never claim "fixed", "passing", or "done" without running the exact proving command (`tsc`, `vitest`, `vite build`, `cargo check`) fresh after the final edit and reading its full output. Linter passing != build or runtime passing.
- **Honest Test Reporting:** Name every failing or skipped test shown in the run, even unrelated ones. Never hide a red test that scrolled past.
- **Unverified-Risk Footer:** End every handoff with 1-2 lines stating what was NOT tested (e.g., physical Android IME, Wayland WebKitGTK) and any remaining risk.
- **OSS PR Hygiene:** Never leave personal `shortcut:` comments or unrelated refactors in external open-source PRs.
