<div align="center">

<img src="art/slopboss-header.png" alt="SLOPBOSS — Autonomous Workforce Solutions" width="860">

<img src="art/slopboss-hero.png" alt="slopboss mascot — a grinning corporate boss on a retro CRT monitor, surrounded by tiny robot developers typing at its keyboard" width="340">

**AN AUTONOMOUS ORCHESTRATOR FOR BOARD-DRIVEN, MULTI-AGENT SOFTWARE DEVELOPMENT**

`FILES OVER STATE` · `RECONCILE OVER DISPATCH` · `COMPLIANCE MANDATORY`

[![Go Reference](https://img.shields.io/badge/GO_REFERENCE-pkg.go.dev-00ADD8?style=for-the-badge&logo=go&logoColor=white)](https://pkg.go.dev/github.com/de-angelov/slopboss) [![Go Version](https://img.shields.io/badge/GO-1.26+-00ADD8?style=for-the-badge&logo=go&logoColor=white)](go.mod) [![Build](https://img.shields.io/badge/BUILD-PASSING-7CFF6B?style=for-the-badge&labelColor=111111)](#development) [![License](https://img.shields.io/badge/LICENSE-MIT-7CFF6B?style=for-the-badge&labelColor=111111)](LICENSE) [![PRs Welcome](https://img.shields.io/badge/PRs-WELCOME-FFB000?style=for-the-badge&labelColor=111111)](#contributing)

[BOOT SEQUENCE](#boot-sequence) · [SYSTEM OVERVIEW](#system-overview) · [HOW IT WORKS](#how-it-works) · [COMMAND MATRIX](#command-matrix) · [THE BOARD](#the-board) · [EVALUATION PROTOCOL](#evaluation-protocol) · [FACILITY LAYOUT](#facility-layout)

</div>

---

> **SYSTEM NOTICE // ALL OPERATORS**  
> This is a live operations manual. The board records the desired work; controller state records leases and recovery evidence.

---

## SYSTEM OVERVIEW

> **MEMO 01-A // ALL PERSONNEL**  
> Most "AI agent" tools give you a single chat loop. **SLOPBOSS gives you a department.**

slopboss reads a plain-Markdown task board, spins up a team of AI coding agents
(Codex, Claude Code, OpenCode, or Antigravity), and keeps the running sessions
continuously reconciled with the board — assigning work, isolating each agent in
its own git workspace, and shutting sessions down as tasks land on the configured integration branch (default: `main`).

Agents coordinate through readable, editable Markdown files. The controller also
stores local recovery state in `workspaces/controller-state.json`, including
worker leases and retry attempts; that file affects recovery across restarts. Only one controller can run per board. If a crash leaves a worker lease unresolved, first verify the worker and all its children have stopped, then run `slopboss recover "Dev Agent 1" --confirm-stopped` (using the affected role). Stop the controller before recovery.

### WHY SLOPBOSS?

- **THE BOARD IS LAW** — `BACKLOG.md`, `TASKS.md`, and `ARCHIVE.md` are human-readable Markdown. The controller serializes lifecycle updates while the running fleet converges to the board.
- **RECONCILE, DON'T FIRE-AND-FORGET** — a control loop keeps live sessions in sync with the board every few seconds, so hand edits and agent edits both take effect.
- **A REAL DIVISION OF LABOR** — one Team Lead grooms and prioritizes; N Dev Agents execute in parallel, each in its own cloned workspace and branch.
- **PLUGGABLE BACKENDS** — run on **Codex** (default), **Claude Code**, **OpenCode**, or **Antigravity** with a flag.
- **BUILT-IN EVALS** — A/B different models and prompts on the same ticket in isolated worktrees and get a token/diff report.
- **LIVE TUI** — watch every agent, its current task, status, and branch in real time.
- **RESILIENT BY DESIGN** — merge detection, retry/backoff on failures, and usage-limit cooldowns are all handled for you.

---

## INSTALLATION

### GO INSTALL

```bash
go install github.com/de-angelov/slopboss/cmd/slopboss@latest
```

### FROM SOURCE

```bash
git clone https://github.com/de-angelov/slopboss.git
cd slopboss
go build -o slopboss ./cmd/slopboss
```

> **SYSTEM REQUIREMENTS:** Go **1.26+**, `git`, and at least one agent backend CLI on your
> `PATH` — [Codex](https://github.com/openai/codex) (default),
> [Claude Code](https://docs.claude.com/en/docs/claude-code) (`--provider claude`),
> [OpenCode](https://github.com/sst/opencode) (`--provider opencode`), or
> [Antigravity](https://antigravity.google) (`--provider agy`).
> `tmux` is also required for `run --detach` and `view`.

---

## BOOT SEQUENCE

### 01 // PREPARE THE FACILITY

```bash
slopboss setup
```

The setup wizard prompts for the board directory, product repo, base branch,
dev-agent count, and backend, then clones the workspaces, creates the base branch
if missing, scaffolds the board, and runs an adaptive tech interview (the agent
asks, you answer, it writes `TECH.md`). Pass any answer as a flag to skip its
prompt (e.g. `--repo ... --agents 2 --skip-interview`).

### 02 // GROOM THE BACKLOG

```bash
slopboss groom
```

Launch an interactive Team Lead session to capture and prioritize work in
`BACKLOG.md`.

### 03 // START THE CONTROL LOOP

```bash
slopboss run
```

`run` opens a live TUI and keeps working until you press `Ctrl-C` (or send
`SIGTERM`), at which point it cancels in-flight sessions and exits cleanly.
To run in a detached tmux session, use `slopboss run --detach`; reconnect with
`slopboss view`. Dashboard names include a hash of the board path to avoid
collisions. If an older basename-only session exists, inspect it with
`slopboss view --session <old-session>` and stop it before starting a new one.

To try agent-led coordination, run `slopboss run --team-lead-mode agent`.
The Team Lead receives a compact board and durable worker-result snapshot and
chooses what needs attention. A changed snapshot triggers another session;
a successful session on an unchanged snapshot is not repeated. An active
coordination session is allowed to finish before the new snapshot is handled.
The existing deterministic planner remains the default (`--team-lead-mode planner`).
Both modes retain the controller's worker leases and explicit recovery flow.
If a detached tmux session already exists, stop it before starting one with a
different mode; `--detach` otherwise reuses the existing session.

The Team Lead can use `slopboss --dir <board> board assign TASK-ID "Dev Agent 1"`
to assign eligible work to a free lane. The command checks the worker, task,
and dependencies under the board lock and accepts a repeated identical assignment.
To request that a finished worker continue the same task, use
`slopboss --dir <board> board resume TASK-ID --reason "specific next step"`.
The request cites the current terminal worker lease; the controller processes
that recorded request once and does not restart a worker without terminal evidence.
Running the command after a later session has finished requests another session.
Agent mode is experimental: worker outcome evidence currently records the process
result, and agent decisions are not a substitute for checking merge and test evidence.
The Team Lead records a structured `acted`, `idle`, or `blocked` result with a
summary. A missing or blocked result requires review and is not silently treated
as success. After investigating, stop the controller and approve one retry with
`slopboss --dir <board> recover "Team Lead Agent" --retry --reason "what changed"`.
The prior outcome and the reason for retry remain in controller state.
For process evidence before recovery, run
`slopboss --dir <board> recover "Dev Agent 1" --inspect`. New leases record the
provider process identity when available. A missing or changed PID is not proof
that its children or a remote worker have stopped; recovery still requires
independent verification.

> **WHERE TO RUN IT:** slopboss resolves which board to use in this order —
> `--dir <board>` if given, else the current directory if it's a board, else the
> **active board recorded by `setup`** (in `~/.config/slopboss/config.md`). So
> after `setup`, bare commands like `slopboss eval groom` work from anywhere and
> print which board they picked; use `--dir` to target a different one.

Switch backends at any time:

```bash
slopboss run --provider claude
```

---

## HOW IT WORKS

```text
SLOPBOSS> monitor --loop --interval 10s

                    ┌────────────────────────────────────────────────┐
                    │                   THE BOARD                    │
                    │  BACKLOG.md   TASKS.md   ARCHIVE.md  (+ docs)  │
                    └────────────────▲──────────────┬────────────────┘
                        grooms /     │              │  polls every 10s
                        promotes     │              │
              ┌──────────────────────┴────┐   ┌─────▼──────────────────┐
              │      TEAM LEAD AGENT      │   │   SLOPBOSS RECONCILE   │
              │    (repo-tl workspace)    │   │         LOOP           │
              └───────────────────────────┘   └───────────┬────────────┘
                                                          │ start / cancel
                                          ┌───────────────┼────────────────┐
                                          ▼               ▼                ▼
                                   ┌────────────┐  ┌────────────┐   ┌────────────┐
                                   │ DEV AGENT 1│  │ DEV AGENT 2│ … │ DEV AGENT N│
                                   │repo-agent-1│  │repo-agent-2│   │repo-agent-N│
                                   └─────┬──────┘  └─────┬──────┘   └─────┬──────┘
                                         └──── branch + verification evidence ────┘
                                                          │
                                                          ▼
                                               controller verifies, lands,
                                               records evidence, archives

SLOPBOSS> [OK] board reconciled // 3 sessions active // awaiting next poll...
```

1. **POLL** — every `10s`, slopboss reads the board files.
2. **RECONCILE** — it compares each task's assigned lane against the sessions that are actually running and computes the difference.
3. **CONVERGE** — it starts a backend session for any assigned-but-not-running task and cancels sessions whose task has moved, changed, or already merged to the integration branch. Cancellation is debounced by a grace period so completion-time board rewrites don't kill live work.
4. **REPEAT** — the TUI refreshes continuously; the loop runs until interrupted.

Worker completion is a handoff, not a completed task. The controller parses the
task's targeted verification command, rebases the worker branch onto the current
configured base branch, reruns verification, then squash-merges and pushes it.
Only after landing does it record the actual verification result and squash
commit in `ARCHIVE.md` with `Status: Done` and a completion date. The controller
also recognizes a task-ID-prefixed squash commit already on the remote base as
landed work, so dependents can proceed if archiving needs recovery.

---

## COMMAND MATRIX

| COMMAND | FUNCTION |
| --- | --- |
| `slopboss setup` | Interactive wizard (like `npm init`): prompts for the board directory, product repo, base branch, dev-agent count, and backend; clones the workspaces, creates the base branch if missing, scaffolds the board files + `CONFIG.md`, then runs an **adaptive tech interview** — the backend asks follow-up questions (slopboss relays each Q&A) and writes `TECH.md`. Any answer given as a flag isn't prompted, so it can run fully non-interactively. |
| `slopboss run` | Run the autonomous reconcile loop with a live TUI until interrupted. |
| `slopboss groom` | Launch a one-off **interactive** Team Lead session to capture and prioritize tasks in `BACKLOG.md`. |
| `slopboss board` | Inspect and update board tasks, assignments, and continuation requests. |
| `slopboss recover` | Inspect worker leases or authorize recovery after verifying a worker has stopped. |
| `slopboss doctor` | Check whether the board can be operated safely. |
| `slopboss view` | Attach to a detached dashboard session. |
| `slopboss eval groom` | Design an eval interactively with the Team Lead, written to `EVAL.md`. |
| `slopboss eval run` | Run the eval (`EVAL.md` at the repo root by default; `--config` to override) and produce a report. |
| `slopboss version` | Print the slopboss version. |

### COMMON FLAGS

| FLAG | COMMANDS | DEFAULT | DESCRIPTION |
| --- | --- | --- | --- |
| `--provider` | `run`, `groom`, `setup`, `eval run`, `eval groom` | persisted (`codex`) | Agent backend: `codex`, `claude`, `opencode`, or `agy`. `setup` **persists** your choice to `CONFIG.md`, and the other commands default to it. |
| `--team-lead-mode` | `run` | `planner` | Team Lead coordination policy: `planner` or experimental `agent`. |
| `--detach` | `run` | `false` | Start or reuse a detached tmux session; attach with `slopboss view`. |
| `--dir` | **all commands** (global) | current directory | Board directory to operate in — run any command against a board from anywhere without `cd`. |
| `--repo` | `setup` | — (prompted) | Product repository to clone into each workspace. |
| `--ssh-url` | `setup` | `--repo` | Origin URL to set after cloning. |
| `--branch` | `setup` | `main` (prompted) | Base/integration branch agents target; **created if the repo doesn't have it**, and persisted to `CONFIG.md`. |
| `--agents` | `setup` | `2` | Number of Dev Agent workspaces to create. |
| `--skip-interview` | `setup` | `false` | Skip the tech-stack interview; leave a placeholder `TECH.md`. |
| `--config` | `eval run` | `EVAL.md` (repo root) | Override the eval file to run (`.md` or `.json`). |
| `--dry-run` | `eval run` | `false` | Prepare prompts and worktrees without invoking the backend. |

> **NOTE:** `slopboss run` discovers how many Dev Agents to drive by counting the
> `repo-agent-*` workspaces created during `setup`.

---

## THE BOARD

The board directory contains Markdown files for coordinating work. `setup`
scaffolds minimal starters you customize per project; the controller also keeps
recovery state under `workspaces/`:

| FILE | CLEARANCE | ROLE |
| --- | --- | --- |
| `BACKLOG.md` | `TEAM LEAD` | Prioritized backlog. The Team Lead grooms this and promotes the top task into a Dev Agent lane. |
| `TASKS.md` | `TEAM LEAD // DEV AGENTS` | The active board — one lane per Dev Agent with the task currently in flight. |
| `ARCHIVE.md` | `CONTROLLER` | Completed-work history. Not loaded into normal agent prompts. |
| `AGENTS.md` | `ALL PERSONNEL` | Common rules every agent must follow. |
| `DEV_AGENT.md` | `DEV AGENTS` | Role instructions for Dev Agents. |
| `TEAM_LEAD_AGENT.md` | `TEAM LEAD` | Role instructions for the Team Lead. |
| `TECH.md` | `ALL PERSONNEL` | Project tech context shared with agents. |
| `CONFIG.md` | `SYSOP` | slopboss's own configuration (product repo, base branch, backend, dev-agent count, and per-provider/per-role models) as `- Key: Value` bullets — written by the setup wizard, read on startup, and used to pre-fill the wizard on re-run. |

### PROVIDER MODELS

Set a board-wide default model with `- Codex model: ...` (or `Claude`,
`OpenCode`, or `Agy`), or use role-specific keys when grooming and implementation
need different models:

```markdown
- Codex dev-agent model: gpt-6-luna
- Codex team-lead model: gpt-6-luna
```

Role-specific values take precedence over a provider-wide value. Leave a value
empty to defer to that backend's normal default.

### TASK FORMAT

A task is a Markdown block with a title, task ID, lifecycle fields, and a
free-form body describing the work — for example:

```markdown
### Add dark-mode toggle to settings
Task ID: SETTINGS-01
Category: AFK
Owner: (unassigned)
Branch: agent/1/dark-mode-toggle
Status: Backlog
Dependencies: none

Add a theme toggle to the settings page that persists the choice to localStorage
and respects the OS `prefers-color-scheme` on first load.
```

The Team Lead moves it into a lane in `TASKS.md`; a Dev Agent implements it on
its branch, runs the focused checks, pushes the branch, and reports the exact
verification command and result. This handoff does not mean the task is done.
The controller owns final verification, landing changes on the configured
product base branch, serialized lifecycle updates, and archiving. The Team Lead
coordinates workers and investigates failures but does not land or archive.
For verification, use a `## Verification` section containing a fenced `sh` or
`bash` script. Its lines are passed to the shell unchanged; add `set -e` if a
script should stop when an intermediate command fails. Single-line
`Verification: ...` commands remain supported. If a command contains explanatory
prose, move the exact command into a fence: ambiguous inline text stops landing.
Board commands serialize their writes using `workspaces/board.lock`. Manual
edits do not acquire that lock; stop the loop and any board commands before
editing board files directly.

Board commands reject documents with duplicate task IDs, repeated section
headings, or more than one top-level heading. If an older `ARCHIVE.md` contains
concatenated snapshots, stop the loop and back up the file before cleaning it:
keep one document heading and one `## Done` section, then compare duplicate
task records and resolve them without losing distinct history. Retry the board
command after the archive has been cleaned. A failed move leaves both files
unchanged.

### LANDING FAILURES AND RECOVERY

If controller verification, rebase, or push fails, the task remains active and
the controller reports the failing step. Inspect that evidence, resolve the
cause, then let the controller retry the task; do not mark it Done or move it to
the archive by hand. If the squash commit reached the configured remote base
but the archive update failed, leave the task record where it is and rerun the
controller. It checks the remote for the task-ID-prefixed landing commit and
reconciles that commit into `ARCHIVE.md` with recovery evidence. If the board
move itself fails (for example, due to malformed archive structure), fix the
reported board issue and rerun the controller so it can record the actual
landing evidence. Do not fabricate or copy an agent's completion claim as
landing evidence.

Older project `AGENTS.md`, `DEV_AGENT.md`, or `TEAM_LEAD_AGENT.md` files may
still contain agent-owned merge or archive instructions. The controller adds a
runtime ownership rule that overrides those conflicting legacy instructions:
workers report evidence, while the controller verifies, lands, and archives.
Update the stale files when practical so future sessions start with consistent
guidance.

---

## EVALUATION PROTOCOL

Compare models, prompts, **and backends** head-to-head on the same ticket. Each
variant runs in an **isolated git worktree** so diffs never collide, and slopboss
collects token and diff metrics into a `report.md`.

You don't hand-write config — **the Team Lead helps you design it**, the same way
`slopboss groom` curates the backlog:

```bash
# 1. Design the eval interactively; writes EVAL.md at the repo root
slopboss eval groom

# 2. Run it — picks up EVAL.md automatically (dry-run first to preview
#    prompts/worktrees without spending tokens)
slopboss eval run --dry-run
slopboss eval run

# Point at a different file only when you want to:
slopboss eval run --config evals/example.md
```

Evals are defined in the same human-friendly Markdown as the board. Structured
settings are `- Key: Value` bullets, each `### section` under `## Variants` is
one variant, and prose is ignored — so a mistyped key is a real error, not a
silent no-op:

```markdown
# Eval: codex-vs-claude

- Task: Add dark-mode toggle
- Prompt mode: bounded

## Variants

### codex-baseline
- Provider: codex
- Model: gpt-5.5

### claude-baseline
- Provider: claude
- Model: claude-sonnet-5
```

Evals run through the same `Provider` abstraction as the orchestrator, so either
backend works. Provider selection resolves per variant with a clear precedence —
**variant `Provider` → file `Provider` → `--provider` flag** — so a single run can
pit Codex against Claude. Token usage and the final-response summary are parsed
live from each backend's own event stream (codex `--json`, Claude
`stream-json`); codex-only knobs (`Profile`, `Config`) are ignored by Claude. On
completion slopboss prints the path to the generated report, e.g.
`evals/<run>/report.md`, whose table includes a **Backend** column.

> **NOTE:** JSON configs are still accepted by `eval run` (`--config foo.json`)
> for automation; the Markdown format is the authoring default. A ready-to-edit
> example lives at [`evals/example.md`](evals/example.md).

---

## FACILITY LAYOUT

slopboss is a single Go binary built on [`cobra`](https://github.com/spf13/cobra)
for its CLI and [`tview`](https://github.com/rivo/tview)/[`tcell`](https://github.com/gdamore/tcell)
for its TUI. It follows the standard `cmd/` + `internal/` layout, with each
internal package owning one concern and the dependencies pointing strictly one
way (foundation → domain → orchestration):

```text
SLOPBOSS> tree --depth 2
slopboss/
├── cmd/slopboss/           # CLI entrypoint + cobra command wiring
└── internal/
    ├── config/             # paths, roles, tuning constants, repo-root discovery
    ├── logx/               # shared append-only event log
    ├── git/                # git plumbing for workspaces & integration branch
    ├── board/              # Task model, board parsing, queries, merge detection
    ├── provider/           # Codex / Claude backend abstraction + monitors
    ├── prompt/             # cache-friendly prompt assembly
    ├── experiment/         # model/prompt A/B eval runner
    ├── orchestrator/       # reconcile loop, scheduler, session lifecycle, groom
    ├── tui/                # live terminal dashboard (implements orchestrator.UI)
    └── setup/              # workspace cloning + board scaffolding
```

The dependency graph is acyclic by design:

```text
SLOPBOSS> trace --dependencies
config ← logx ← git ← board ← prompt ← experiment
                        ↑         ↑
        provider ───────┴─────────┴──→ orchestrator ← tui
cmd/slopboss wires everything together

SLOPBOSS> [OK] dependency graph acyclic
```

The orchestrator owns all mutable session state behind a single mutex and exposes
a read-only `Snapshot` so the TUI renders without touching that state directly —
which is why `tui` depends on `orchestrator`, and never the reverse.

Key design choices:

- **FILES OVER STATE.** Markdown files record desired work; local controller state records worker leases and recovery evidence. After an interrupted run, unresolved leases can require inspection and explicit recovery before work resumes.
- **RECONCILE OVER DISPATCH.** Rather than firing tasks once, the loop continuously drives observed state toward the board's desired state.
- **BOUNDED AGENTIC TURNS.** Grooming sessions are capped to keep token growth from ballooning superlinearly; hitting the cap simply resumes from the updated board next poll, so nothing is lost.

---

## DEVELOPMENT

```bash
go build ./...     # compile
go test ./...      # run the test suite
go vet ./...       # static checks
```

Build a versioned binary:

```bash
go build -ldflags "-X main.version=$(git describe --tags --always)" -o slopboss ./cmd/slopboss
```

---

## CONTRIBUTING

Issues and pull requests are welcome. Make sure `go test ./...` and `go vet ./...`
pass, keep changes focused, and describe the behavior your change affects.

> **PERSONNEL NOTE:** Management reviews all submissions. Productivity is mandatory.
> Enthusiasm is optional.

---

## LICENSE

Released under the [MIT License](LICENSE).

> **ART DEPARTMENT:** Mascot character studies and hardware concepts live in [`art/`](art/).

```text
╔══════════════════════════════════════════════════════════════════════╗
║  END OF TRANSMISSION // SLOPBOSS INDUSTRIES // EST. 1984             ║
║  UNAUTHORIZED PRODUCTIVITY IS PROHIBITED                             ║
╚══════════════════════════════════════════════════════════════════════╝
```
