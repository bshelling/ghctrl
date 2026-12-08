# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Build and Test Commands

### Build
```bash
make build           # Build bin/ghctrl (version from git describe)
make install         # Install to $PREFIX/bin (default: ~/.local/bin)
make rex-install     # Save Lua module to ~/.config/ghctrl/ghctrl.lua
```

### Test
```bash
make test            # Run all tests
make race            # Run tests with race detector
go test ./internal/ui -run TestConfirmFlow  # Run a single test
```

### Lint and Format
```bash
make lint            # Run go vet and staticcheck (if installed)
make fmt             # Format all Go files
```

### Verify API Integration
```bash
go run ./cmd/ghctrl list prs        # Read-only check against the real GitHub API
go run ./cmd/ghctrl list actions    # Checks auth and the configured repos
```

## Architecture

`ghctrl` is a Bubble Tea TUI that runs in Rex panes. Rex has no pane-rendering plugin API, so each pane runs the `ghctrl pane <section>` binary. A Lua action (`gh_dashboard`, bound to `shift+cmd+g`) opens a 2×2 window with four sections. Another action (`gh_refresh`, bound to `shift+cmd+r`) types `ctrl+r` into every ghctrl pane in the session to refresh them all at once. `shift+cmd+g` overrides Rex's default Go to Directory and Find Previous keybindings.

### Layering

The codebase is layered as:

```
cmd/ghctrl/main.go
  ↓
internal/sections/{prs,actions,approvals,mentions}.go
  ↓
internal/ui/{model,section}.go
internal/github/*.go
internal/rexstatus/status.go
internal/review/{model,tree,diff}.go
internal/sidebar/sidebar.go  →  internal/scope/scope.go
```

- **cmd/ghctrl**: Entry point, subcommands (pane, list, review, lua, rex-snippet, version, help). Embeds the Lua module from `cmd/ghctrl/ghctrl.lua`.
- **internal/sections**: One constructor per pane (`PRs`, `Actions`, `Approvals`, `Mentions`). Each returns a `ui.Section` with fetch logic, quick actions, and status reporting.
- **internal/ui**: Generic Bubble Tea pane. Owns all terminal interaction (list, filter, details, confirm, input). Sections supply data and actions; UI owns the rendering and keybindings. Uses a custom `dividerDelegate` (in `internal/ui/delegate.go`) that embeds `list.DefaultDelegate` and adds a dotted muted-teal divider line under each item. Sections with `ShowProgress` get an extra bar line (`internal/ui/progress.go`, from `Item.Progress`/`Item.Tone`). List delegates have a single fixed height, so `setItems` swaps in a progress-enabled delegate only while some displayed item has `Progress >= 0`; items without progress keep a blank line. Progress values come from `github.RunProgress` (`runs/{id}/jobs`, mean of per-job step completion floored to 5; completed runs cached; success = 100 with no call). The `attempts/{n}/jobs` endpoint 404s on some org repos, so don't switch to it. `Deps.withProgress` fills progress only for the first `MaxItems` items, 5 lookups at a time. Caps displayed items at `env.MaxItems` and shows "Section (n of total)" when capped. `ctrl+r` refreshes in every mode without leaving it.
- **internal/github**: GitHub REST and GraphQL via `go-gh`. Auth comes from the `gh` CLI (`gh auth login`). Includes an ETag transport to replay cached bodies on 304 and save rate limit. PRs and Approvals use per-repo GraphQL `repository.pullRequests` queries instead of the search API (GitHub's search API refuses some SAML-protected org repos that repository queries can still read).
- **internal/rexstatus**: OSC 7501 program-status reports for Rex tab and session indicators.
- **internal/config**: Loads `~/.config/ghctrl/config.yaml` (or `$GHCTRL_CONFIG` / `$XDG_CONFIG_HOME`). Validates and deduplicates `repos` (case-insensitively) and clamps `max_items` to 1–50.
- **internal/sys**: OSC 52 copy and `rex open` for URLs (works over remote Rex connections).
- **internal/scope**: Cross-process repo selection. Panes are separate processes, so the sidebar writes the selected repo to `$XDG_STATE_HOME/ghctrl/scope-<group>` (atomic rename) and panes poll it with a `Watcher` (re-reads only on mtime/size change). `Resolve` is the one place that enforces "a configured repo, else the first". `gh_dashboard` passes a per-window `--group` to the sidebar and all four panes.
- **internal/sidebar**: The repo picker (`ghctrl sidebar`). It lists `cfg.Repos` with ui's delegate, and `enter` writes the scope. No API calls.
- **Scoping in panes**: `ui.Env.Scope` is polled every second. On a change the model clears, refetches, and drops any in-flight `fetchedMsg` from the old scope. The scope reaches `Section.Fetch` via the context (`ui.WithScope`/`ui.ScopeFrom`), and `sections.Deps.repos(ctx)` narrows to it. `ghctrl list` is unscoped (all repos).
- **internal/review**: Full-screen PR review view (`ghctrl review` or `v` from panes). `model.go` is the Bubble Tea view with two tabs (Files and Updates), handling all keyboard input and modal flows; `tree.go` and `diff.go` are pure renderers for the file tree (collapsed chains, status letters, viewed marks) and unified diff (line-number gutter, hunk navigation, wrap). The API interface makes it testable with a fake. Reuses `ui.RenderModal`/`Overlay`/`NewMessageBox` for the review submission modal. `Action.Exec` (ui) runs a command full-screen via `tea.ExecProcess` when it returns non-nil; inside Rex the action's `Run` opens a tab instead.

### Section/Action/Item Abstraction

Each section exposes:

- **Fetch**: Returns `[]ui.Item` from the GitHub API.
- **Actions**: A slice of `ui.Action` structs, each with:
  - `Key`: The keybinding (e.g., `"m"` for merge).
  - `Help`: Short help text shown in the UI.
  - `When`: Optional predicate; action applies only if `When(item)` returns true.
  - `Confirm`: Optional y/n prompt before running.
  - `Input`: Optional text input collected before running.
  - `Run`: The action implementation (`func(ctx, item, input) (successMsg, error)`).
  - `Local`: If true, doesn't trigger a refresh afterwards (for copy, open).
- **Status**: Maps the current items to a `rexstatus.Report` (state, kind, message).

`SHORTCUTS.md` is the user-facing key reference. Update it whenever you add or change a key, action, `When`/`Confirm`/`Input` rule, Lua binding, or CLI subcommand. Also note that the bubbles `list` defaults `g`/`G`/`h`/`l`/`b`/`u`/`f`/`d` are deliberately rebound in `ui.New()` to free letters for actions.

#### Adding a Quick Action

1. Add an entry to the section's `Actions` slice in `internal/sections/<section>.go`.
2. Set `Key` and `Help` (these appear in the UI's help view).
3. Implement `Run` to call a `github.Client` method or perform the action.
4. Set `When` if the action only applies to certain items.
5. Set `Confirm` for destructive actions (returns a y/n prompt).
6. Set `Input` if the action needs text (e.g., comment body).
7. Set `Local: true` for actions that don't modify remote state (copy, open).

#### Adding a New Section

1. Create `internal/sections/<name>.go` with a constructor `func Name(d Deps) ui.Section`.
2. Implement `Fetch`, `Actions`, and `Status`.
3. Add the section name to `sections.Names` in `internal/sections/common.go`.
4. Add a case to `ByName` in `internal/sections/common.go`.
5. Update `cmd/ghctrl/ghctrl.lua` to include the new section in the dashboard.

### ETag Transport

The GitHub client wraps `go-gh` with an in-memory ETag cache (`internal/github/client.go`). On each request, it stores the response body and ETag header. On subsequent requests, it sends `If-None-Match`. On a 304 Not Modified response, it replays the cached body. This saves rate limit and reduces latency.

### Repo Scoping

Every pane looks ONLY at repos listed under `repos:` in `config.yaml`. Repo auto-discovery (via user events or PR search) was removed. With no repos configured, each pane shows a setup hint and reports Rex status `idle`; `ghctrl list` errors with a hint. Dashboard panes show one repo at a time (the sidebar's pick, see `internal/scope`). When panes are scoped or exactly one repo is configured, subtitles show just the repo name without the owner (see `repoLabel` in `internal/sections/common.go`).

## Rex Constraints

- **No `io.popen` or `os.execute`**: they raise errors in Rex Lua (use `rex.exec`). Long-running work must live in the Go binary.
- **Action timeout**: Rex actions time out at 30 seconds. Quick actions run in the Go binary via `ghctrl pane <section>`.
- **Terminal block flavor**: `com.superlogical.terminal.shell` with `options.command` (array) and `path_prepend` (array of directories to prepend to `PATH`).
- **Rex API**: Verify argument names with `rex api describe <method>` before writing Lua.
- **OSC 7501**: Program-status reports are written to `/dev/tty` to bypass the TUI's stdout buffer.

## Testing

### GitHub API Tests

`internal/github/github_test.go` includes:

- An `httptest` fake GitHub server.
- A host-rewriting transport that rewrites `github.com` to `localhost:port`.
- Fixtures for PRs, runs, mentions, etc.

Add tests for new API calls here. The fake server returns canned responses; the transport rewrites hosts so `go-gh` talks to the fake.

**GraphQL fake gotcha**: The fake matches queries by substring, so fixture keys must be unique. `"viewer"` matched inside `"requestedReviewer"`, which is why the key is `"{viewer{login}}"`.

**GitHub file anchor gotcha**: GitHub's per-file anchor on the files page is `#diff-<sha256(path)>` (hex SHA-256 of the path). The review view's `o` action on Files tab constructs this to jump to the selected file on GitHub.

**Run progress endpoint gotcha**: The `attempts/{n}/jobs` endpoint 404s on some org repos, so don't switch to it. Use `runs/{id}/jobs` instead.

### UI Tests

`internal/ui/model_test.go` includes:

- A test harness for simulating key presses and messages.
- Tests for confirm flow, input flow, detail view, etc.

Add tests for new UI states or interactions here.

### Exercising the TUI headlessly

`ghctrl pane` needs a tty. To capture a frame without Rex: `(sleep 15; printf q) | script -q out.txt /bin/sh -c 'stty cols 100 rows 30; exec ./bin/ghctrl pane prs'`. Startup stalls ~5s because `script` never answers termenv's OSC 11 background-color query; that's a harness artifact, not a bug. `ghctrl list <section>` prints the same data plus the computed Rex status without a tty.

## References

- Rex docs: https://www.superlogical.com/rex/docs (append `.md` to any page for markdown; `llms-full.txt` has everything). Most relevant: `customize/actions`, `reference/lua`, `reference/api`, `build/program-status`.
