# ghctrl

[![CI](https://github.com/bshelling/ghctrl/actions/workflows/ci.yml/badge.svg)](https://github.com/bshelling/ghctrl/actions/workflows/ci.yml)

GitHub dashboard for the Zellij terminal multiplexer. `ghctrl` is a Bubble Tea TUI that runs in Zellij panes, displaying pull requests, Actions runs, approval requests, and mentions.

![ghctrl dashboard: repo sidebar with My PRs, My Actions, Approval Requests and Mentions panes](doc/screenshot.png)

## Requirements

- Go 1.23+
- [gh CLI](https://cli.github.com/) authenticated (`gh auth login`)
- [Zellij](https://zellij.dev/) 0.46 terminal multiplexer

## Installation

```bash
# Build and install the binary
make install

# Write the dashboard layout to ~/.config/zellij/layouts/ghctrl.kdl
make zellij-install
```

Start the dashboard with one of:

```bash
zellij --layout ghctrl                  # new Zellij session
zellij action new-tab --layout ghctrl   # new tab in a running session
ghctrl dashboard                        # new "GitHub" tab (or a new session outside Zellij)
```

Optional keybindings go in `~/.config/zellij/config.kdl` (see [Zellij shortcuts](SHORTCUTS.md#zellij-shortcuts-anywhere-in-zellij)):

```kdl
keybinds {
    shared_except "locked" {
        bind "Alt g" { Run "ghctrl" "dashboard" { background true; }; }
        bind "Alt r" { Run "ghctrl" "refresh" { background true; }; }
    }
}
```

`ghctrl` must be on the PATH that Zellij was started with. Run `ghctrl zellij-snippet` to see the setup steps.

## Usage

The dashboard opens a "GitHub" tab with a repo sidebar on the left (16% of the width) and four panes in a 2×2 grid, with Zellij's tab bar on top and status bar at the bottom. Panes close when their program exits. The panes show one repo at a time: pick a repo in the sidebar (`enter`) and all four clear and refetch for it. The first configured repo is selected when the dashboard opens.

- **Top-left (prs)**: Your open pull requests
- **Top-right (actions)**: Your recent workflow runs
- **Bottom-left (approvals)**: PR review requests and deployment gates
- **Bottom-right (mentions)**: Unread @-mentions and team mentions

### Zellij Commands

| Command | Does |
|---------|------|
| `ghctrl dashboard` | Open the dashboard in a new **GitHub** tab (outside Zellij, starts a session with the dashboard layout) |
| `ghctrl refresh` | Refresh all ghctrl panes in the current session |
| `zellij run -- ghctrl pane <section>` | Run one pane in a new Zellij pane |

Each dashboard has its own sidebar selection. The optional `Alt g` and `Alt r` keybindings are shown under [Installation](#installation).

You can also run individual panes directly:

```bash
ghctrl pane prs        # or actions, approvals, mentions
ghctrl sidebar         # repo picker; panes started without --group follow it
```

Panes and the sidebar share their selection through a small file in `$XDG_STATE_HOME/ghctrl` (default `~/.local/state/ghctrl`), named by `--group`. The dashboard gives each dashboard its own group.

### PR Review View

Press `v` on any PR in **My PRs** or **Approval Requests** to open a full-screen review view. Inside Zellij it opens in a new tab named `PR #N`, and `q` quits and closes that tab. Outside Zellij it runs full-screen in the current terminal. The view has two tabs:

- **Files (`2`, default)**: file tree with collapse/expand, unified diff with line numbers, and viewed-state tracking (synced to GitHub). Navigate with `n`/`p`, mark files viewed with `x`, and open on GitHub with `o` (jumps to the file's anchor).
- **Updates (`1`)**: checks summary (failing checks listed) and a timeline of commits, force-pushes, reviews, and comments (newest first). Entries after your last review are marked **NEW**.

Submit reviews with `a` (approve), `c` (request changes), or `r` (comment); all three require a message.

You can also run it from the command line:

```bash
ghctrl review owner/repo 123
ghctrl review owner/repo#123
ghctrl review https://github.com/owner/repo/pull/123
```

## Keys

**Full reference: [SHORTCUTS.md](SHORTCUTS.md).** It covers every key, prompt, filter key, CLI command, and the Zellij built-ins worth knowing. Quick summary:

### Global Keys (All Panes)

| Key           | Action                      |
|---------------|----------------------------|
| `enter`       | View details                |
| `o`           | Open in browser             |
| `g`, `ctrl+r` | Refresh now                 |
| `/`           | Filter                      |
| `?`           | Help                        |
| `q`           | Quit                        |

**Note:** `ctrl+r` works in every mode (list, detail, confirm, input) without leaving it.

### Section-Specific Keys

#### PRs

| Key | Action                 |
|-----|------------------------|
| `v` | View changes           |
| `y` | Copy branch name       |
| `m` | Merge                  |
| `d` | Toggle draft status    |

#### Actions

| Key | Action              |
|-----|---------------------|
| `r` | Re-run failed jobs  |
| `R` | Re-run all jobs     |
| `x` | Cancel run          |

#### Approvals

| Key | Action                       |
|-----|------------------------------|
| `v` | View changes (PR)            |
| `a` | Approve (PR or deployment)   |
| `c` | Request changes (PR)         |
| `r` | Comment (PR)                 |
| `x` | Reject deployment            |

#### Mentions

| Key | Action              |
|-----|---------------------|
| `r` | Reply to comment    |
| `m` | Mark as read        |

## Configuration

Configuration lives at `~/.config/ghctrl/config.yaml` (or `$GHCTRL_CONFIG` / `$XDG_CONFIG_HOME`).

```yaml
# GitHub host (empty uses gh CLI's default; set for GHES)
host: ""

# Poll interval (minimum 15s, default 5m)
poll_interval: 5m

# Repos to watch (every pane looks ONLY at these repos; the dashboard
# sidebar lists them and the panes show the selected one)
repos:
  - owner/repo1
  - owner/repo2

# Maximum items displayed per pane (default 12, clamped 1-50)
max_items: 12

# PR merge method: squash, merge, or rebase
merge_method: squash
```

See `config.example.yaml` for a commented example.

**Important:** With no repos configured, panes show a setup hint, and `ghctrl list` errors with instructions.

## Run Progress Bars

Workflow runs in **My Actions**, and deployment gates in **Approval Requests**, show a 20-segment bar under the item. Each segment is 5%. The left label is always `0%`; the right label shows the current percentage (it reads `100%` when the run finishes):

```
0% ▕▉▉▉▉▉▉▉▉▉▉▉▉▉▉▉▉▉▉▉▉▏  35%   (first 7 bright green, the rest dim)
```

- **How progress is measured:** each job of the run counts equally. A job's share is its finished steps over its total steps; skipped and cancelled steps don't count as finished. The total is floored to a multiple of 5.
- **Colors:**
  - **Successful runs:** full bar, soft green.
  - **Running jobs:** partial bar, soft green.
  - **Failed or cancelled runs:** stop where they failed, in muted red.
- **Updates:** bars refresh with the pane (every `poll_interval`, `g`/`ctrl+r`, or `ghctrl refresh`).
- **Exact numbers:** `enter` shows the exact percentage in the details, and `ghctrl list actions` prints `[N%]`.
- **Approvals pane:** the bar line only appears there while a deployment gate is waiting.

## Status Indicators

Each pane emits OSC 7501 program-status reports. Zellij shows them in its Inbox & Attention system: a marker in the pane frame title, a symbol next to the tab name, the session indicator, and the inbox (for example, a failing PR shows as "Failed: 2 open PRs · 1 failing"). The states are:

| Section   | State                                                                      |
|-----------|----------------------------------------------------------------------------|
| **prs**       | `idle` (default) or `error` when any PR has failing checks             |
| **actions**   | `working` while runs are active; `error` if the newest finished run failed; otherwise `idle` |
| **approvals** | `blocked/permission` when anything is pending                          |
| **mentions**  | `blocked/question` when there are unread mentions                      |
| _(any pane)_  | `error` on fetch failure; `blocked/auth` on 401                        |

Panes emit `state=clear` on exit.

## Troubleshooting

Use `ghctrl list <section>` to fetch data once and print it as plain text (no TUI). This is handy for checking authentication, configuration, and API connectivity:

```bash
ghctrl list prs
ghctrl list actions
```

If no repos are configured, `ghctrl list` will error with instructions to add repos to your config file.

## Known Limitations

- **Team review requests under SAML**: Org SAML enforcement may prevent looking up the viewer's team memberships. When that happens, only direct user review requests match in the Approvals pane; team requests are skipped.
- **Repo-scoped only**: All panes look exclusively at repos listed in `config.yaml`. There is no auto-discovery based on user activity or PR history.

## GitHub Enterprise Server

`ghctrl` works with GHES through the `gh` CLI's host configuration. Set the host in both places:

```bash
gh auth login --hostname ghes.example.com
```

Then in `~/.config/ghctrl/config.yaml`:

```yaml
host: ghes.example.com
```

## License

This project is licensed under the [MIT License](LICENSE). Contributions are welcome; see [CONTRIBUTING.md](CONTRIBUTING.md).
