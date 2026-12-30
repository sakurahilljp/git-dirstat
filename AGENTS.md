# Project Rules & Guidelines

This document defines the operational rules and guidelines for AI agents and contributors working on the `git-dirstat` project.

---

## 1. Git Operation Rules (CRITICAL)

All AI agents and automated tools must strictly adhere to the following Git operation protocols:

### 1.1. Commits (`git commit`)
- **Explicit Approval Required**: Never run `git commit` without explicit user permission.
- **Workflow**:
  1. Stage changes using `git add <files>` (approval NOT required for staging).
  2. Verify staged diff using `git diff --cached` and check `git status`.
  3. Present the proposed commit message and a summary of staged changes to the user.
  4. Wait for explicit user confirmation/approval before executing `git commit`.

### 1.2. Remote Operations (`git push`, Remote Branches & Tags) and Local Tags
- **Explicit Approval Required**: Never execute any remote modification command without explicit user permission.
- **Restricted Commands**:
  - `git push` (branches, tags, or force push)
  - Creating, updating, or deleting remote branches or tags
  - Modifying remote configurations (`git remote set-url`, etc.)
- **Local Tags & `followTags` Caution**: Creating, updating, or deleting local tags (e.g., `git tag -a vX.Y.Z`, `git tag -f`, `git tag -d`) also requires explicit user approval. Because `push.followTags` may be enabled in the user's Git config, state explicitly whether annotated tags will be pushed with a branch push (and pass `--no-follow-tags` if only the branch push was approved).
- **Workflow**:
  1. Clearly describe the target remote, branch, or tag to be pushed or modified.
  2. Ask the user for explicit approval.
  3. Execute only after confirmation is granted.

### 1.3. Local Staging & Read-Only Operations (No Approval Needed)
- The following operations do NOT require prior approval:
  - `git add <file>` (staging local edits)
  - `git status`, `git diff`, `git log`, `git show`, `git tag -l` (inspection commands)
  - Local unit and integration tests (`go test ./...`, `make test`, `make build`)

### 1.4. Feature Branch & Subagent Workflow
- **Working Branch Required**: When implementing features, bugfixes, or refactoring, never develop directly on `main`. Always create and switch to a dedicated local working branch (`feature/<name>`, `fix/<name>`).
- **Test Authoring (`test-specialist`)**: Prior to code review, engage the `test-specialist` subagent to create or expand exhaustive unit and E2E test suites, edge cases, and boundary validations.
- **Stage & Code Review (`code-reviewer`)**: Once implementation and tests are complete, stage all changes (`git add`), export `git diff --cached` (and `git status --short` if helpful) to a scratch file outside the repository working tree—because `code-reviewer` has no `run_command` tool—and invoke `code-reviewer` with that file path for independent architectural, safety, and quality review before requesting commit approval.
- **Commit Approval**: Present the commit message and staged diff summary to the user; execute `git commit` only upon explicit user confirmation.
- **Main Integration (Default: Squash & Fast-Forward)**: In principle, integrate the feature branch into `main` as a single squashed commit with fast-forward history—execute each write `git` command separately per Section 1.5. If the branch has multiple commits, either squash them into one commit on the branch (e.g., `git reset --soft main` after ensuring the branch is based on current `main`, followed by an approved `git commit`) before running `git checkout main` and `git merge --ff-only <branch>`, or run `git checkout main` and `git merge --squash <branch>` followed by an approved `git commit`. If it is already a single commit, run `git checkout main` and `git merge --ff-only <branch>`. If an alternative merge strategy is required, the user will explicitly specify it.
- **Branch Cleanup**: Delete the integrated local working branch immediately following integration into `main`—use `git branch -d <branch>` after `git merge --ff-only`, or `git branch -D <branch>` after confirming the `git merge --squash` commit is on `main` (per Section 1.5, standalone with `BypassSandbox: true`).

### 1.5. Terminal Sandbox Execution
- **Write/Remote `git` Commands**: Run `git` commands that write to `.git` or access remotes (`git add`, `git checkout`, `git commit`, `git tag` excluding `git tag -l`, `git merge`, `git branch -d`/`-D`, `git push`, etc.) with `BypassSandbox: true` on the first attempt as standalone commands (do not chain them with build/test commands or shell operators such as `&&`, `;`, or `|`).
  - Note: Using `BypassSandbox: true` does **not** waive the explicit user approval rules in Sections 1.1 and 1.2.
- **Read-Only `git` Commands & Local Checks**: Keep read-only `git` commands (`git status`, `git diff`, `git log`, `git show`, `git tag -l`) and local builds/tests (`go test ./...`, `make test`, `make build`) inside the standard sandbox (`BypassSandbox: false`).

---

## 2. Code Quality & Build Standards

### 2.1. Toolchain & Dependencies
- **Go Version**: Go >= 1.26.
- **Git CLI Version**: External `git` CLI `>= 2.0.0` required (`>= 2.31.0` recommended for single-pass merge-commit stats in Detailed Log and `churn`).
- **Disallowed Dependencies**: Zero `go-git`, `go-billy`, `sergi/go-diff`, or `golang.org/x/sync` dependencies.

### 2.2. Git CLI Engine Policy
- All Git operations invoke the external `git` CLI (`>= 2.0.0` required; `>= 2.31.0` recommended) via `exec.CommandContext` with end-to-end `context.Context` propagation (Exit Code `130` on `SIGINT`/`SIGTERM` cancellation with empty `stderr`).
- Do **NOT** use `--no-renames` (Git 2.9+), `--absolute-git-dir` (Git 2.13+), or `--end-of-options` (Git 2.24+); retain the Git `< 2.31` fallback for `--diff-merges=first-parent`.
- **Required Reading**: Before modifying or reviewing `pkg/gitutil`, `pkg/filter` (`PathFilter.ShouldProcess`), `cmd/` execution/cancellation paths, `tui.Options` loaders, or Git-related tests, read [docs/git-cli-policy.md](docs/git-cli-policy.md) for the full policy (operation scope, formats, provider/caching design, env/config isolation, diff flags, pathspec pushdown, and compatibility constraints).

### 2.3. Testing & Formatting
- **Testing**: `make test` runs `go test -v ./...` only. Before requesting commit approval, ensure all unit tests (`pkg/...`, `cmd/...`) and E2E tests (`test/...`) pass (`make test`), and run race detection (`go test -race -count=1 ./...` before requesting commit approval; affected packages may be used for intermediate iterations).
- **Formatting & Static Checks**: Check formatting read-only with `gofmt -l .` and run `go vet ./...`. Do **not** silently bundle pre-existing formatting fixes in unrelated files into a feature/fix commit—report them separately and ask before modifying them.
- **Existing Tested Contracts**: Do not alter behaviors locked in by existing tests unless explicitly requested by the user; if a fix conflicts with an existing contract test, preserve the contract or ask the user first.

### 2.4. Documentation
- Keep [README.md](README.md), [CHANGELOG.md](CHANGELOG.md), and [docs/](docs/) up to date with user-facing and architectural changes.
- Keep EN/JA pairs aligned when updating them (`docs/software-design.md` ↔ `docs/software-design.ja.md`, and `RELEASE_NOTES.md` ↔ `RELEASE_NOTES.ja.md`), and verify internal Markdown links and heading anchors after doc or release edits.
- On each release, update both [RELEASE_NOTES.md](RELEASE_NOTES.md) and [RELEASE_NOTES.ja.md](RELEASE_NOTES.ja.md) alongside [CHANGELOG.md](CHANGELOG.md):
  - In `RELEASE_NOTES.md` and `RELEASE_NOTES.ja.md`:
    - Prepend the released version (no `[Unreleased]` section).
    - Write from a CLI/TUI user perspective (highlights, new features, improvements/fixes, breaking changes/requirements, brief usage/keybinding examples).
    - Link to the corresponding [CHANGELOG.md](CHANGELOG.md) entry for Go API or internal implementation details.
  - In `CHANGELOG.md`, keep an empty `## [Unreleased]` section above the newly released version header.
