<!-- todo:guide — managed by todo; this block is rewritten on save. Docs: https://github.com/candy-tools/todo
This file is a todo list managed by "todo", a terminal TODO app:
https://github.com/candy-tools/todo

todo watches this file and reloads it automatically when it changes on disk, so
you — human or agent — can edit it directly in any editor. Keep to this format
so todo can parse what you write:

  # Heading           Headings ("#" to "######") are categories; they nest by
                      heading level.
  - [ ] Open task     A "- [ ]" line is an open task; "- [x]" marks it done.
  - [/] In progress   "- [/]" flags a task in progress, "- [>]" defers it.
  - [x] Done task     Tasks must live under a category heading.
    - [ ] Subtask     Indent by two spaces to nest a subtask under a task.
    Description text  An indented, non-checkbox line is the task's description.

Notes for editors:
- Text above the first heading (this block included) is preserved on save.
- todo rewrites the file into the canonical form above on every change, so any
  other free-form markdown placed between items is not kept.

Prefer the CLI over editing by hand: it writes this file in the exact format
above. `todo add`, `todo done|progress|defer|reopen`, `todo edit`, `todo rm`
and `todo list --json` cover the common actions — run `todo --help`.
-->

# Fix the media libraries

- [ ] Fix the media libraries and remove their temporary exclusions
  Repair TestGetCmd (ffmpegtranscode) and TestProbeVideo (ffprobe), bring ffmpegtranscode to 70% coverage, resolve the gosec G204/G304 and govet reflect.Ptr lint findings, then remove the temporary test, coverage and lint exclusions (Makefile MEDIA_PKGS / COVERAGE_SKIP, .golangci.yaml paths).

# Verify and code quality

## Fix the verify process

- [x] Run the test suite only once in verify
  Don't run both test and coverage; write one cover profile and have the coverage gate read it.
- [ ] Add a formatting gate via golangci v2 formatters
  gofumpt plus goimports/gci in the formatters: section, so golangci-lint run checks them.
- [ ] Clean dead golangci settings
  Settings for linters that aren't enabled (e.g. gocognit), linters listed twice (unused is in standard), non-linters in exclusions (noop).
- [ ] Pin tool versions in one place shared by local make and CI
  tools/go.mod used through go tool -modfile, or version vars in the Makefile that CI reads; keep tool deps out of a library's main go.mod.
- [ ] Make CI call the same make targets as local verify
  No separate lint action or install steps that can drift; trigger on pull_request too, not only push.
- [ ] Replace the awk coverage parser with go-test-coverage
  vladopajic/go-test-coverage: per-package and total thresholds plus exclusions from a config file.
- [ ] Make check-git-clean catch untracked files
  Use git status --porcelain instead of git diff --quiet.

## Cheap high-value checks

- [ ] go mod tidy -diff
  Fails when go.mod/go.sum aren't tidy.
- [ ] go mod verify
  Checks that downloaded modules match go.sum.
- [ ] govulncheck ./...
  Reports known CVEs only in reachable code.
- [ ] go test -race -shuffle=on
  Catches data races and tests that depend on run order.
- [ ] Generated-code freshness check
  go generate ./... then git diff --exit-code.
- [ ] Short fuzz runs for parsers and normalizers
  -fuzztime=10s.

## Linters to add

- [ ] Correctness linters
  errorlint, nilerr, nilnil, bodyclose, noctx, contextcheck, rowserrcheck/sqlclosecheck, forcetypeassert, exhaustive.
- [ ] Idiom and modern Go linters
  gocritic, revive, modernize, intrange, perfsprint, usestdlibvars, unconvert, unparam, errname.
- [ ] Test linters
  thelper, tparallel, testifylint when testify is used.
- [ ] Docs linters
  revive exported rule (doc comments on the public API), godot, misspell.
- [ ] Enforce architecture layers with depguard
  Turn documented layer rules (e.g. a go-deps-view config) into failing lint rules; go-arch-lint is the heavier option.

## Library-specific checks

- [ ] gorelease before tagging
  golang.org/x/exp/cmd/gorelease (built on apidiff): detects breaking API changes against the last tag and reports the next semver.
- [ ] go directive floor check
  Fail if go.mod's go line rises above the chosen minimum; go get bumps it silently and consumers inherit it.

## Repo hygiene

- [ ] actionlint and zizmor for GitHub workflows
  zizmor flags Actions security issues, such as actions pinned to a tag instead of a SHA.
- [ ] shellcheck for scripts
- [ ] typos or codespell for docs and comments
- [ ] gitleaks for committed secrets
- [ ] Renovate or Dependabot for dependency and Action updates

## Standardize across projects

- [ ] Shared base .golangci.yaml that each project extends
- [ ] Shared go.mk Makefile include
  Tool pins plus standard targets: fmt, lint, tidy-check, vuln, test-race, coverage, verify.
- [ ] Reusable GitHub workflow that calls make verify
- [ ] Split a fast make check from the full make verify
  check (fmt, tidy, lint, unit tests with -race) for pre-commit via lefthook; verify for CI and before tagging.

# pending

- [ ] docker compose

# Pipelines

- [ ] Replace the mock nodes with real ffmpeg nodes
  Pipelines already run as the hidden jobs job "pipeline" (pipelines.Service.Execute); swap the mock nodes for real ffmpeg nodes once the media libraries are fixed.
- [x] Single property node with a type dropdown
  Replace the per-type property nodes with one property node whose dropdown switches the loaded type.
- [x] Duplicate pipeline action
  Add a Duplicate option to each pipeline's actions in the pipelines list.
- [x] Edit nodes in a dialog
  Open an editor dialog on node double-click or from an Edit button in the right panel.
- [x] Read-only right panel
  The editor's right panel shows only a read-only view of the selected node's data.
- [x] Pipeline detail view
  Clicking a pipeline in the main list opens a detail view with forms for its properties, a Run action, and a list of executions with their logs.
