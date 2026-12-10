# ghctrl Shortcuts

Every key and command ghctrl responds to, grouped by where you use it.

- [Zellij shortcuts (anywhere in Zellij)](#zellij-shortcuts-anywhere-in-zellij)
- [Keys in every pane](#keys-in-every-pane)
- [Quick actions per pane](#quick-actions-per-pane)
- [Prompts and the details view](#prompts-and-the-details-view)
- [PR review view](#pr-review-view)
- [Filtering](#filtering)
- [Zellij commands](#zellij-commands)
- [Command line](#command-line)
- [Useful Zellij built-ins](#useful-zellij-built-ins)

---

## Zellij shortcuts (anywhere in Zellij)

Optional. ghctrl doesn't bind these itself; add them to `~/.config/zellij/config.kdl`:

```kdl
keybinds {
    shared_except "locked" {
        bind "Alt g" { Run "ghctrl" "dashboard" { background true; }; }
        bind "Alt r" { Run "ghctrl" "refresh" { background true; }; }
    }
}
```

| Shortcut | Command | What it does |
|---|---|---|
| `Alt g` | `ghctrl dashboard` | Open a **GitHub** tab with a repo sidebar on the left and four panes: My PRs, My Actions, Approval Requests, Mentions |
| `Alt r` | `ghctrl refresh` | Refresh **every** ghctrl pane in the current Zellij session, from any tab |

> `ghctrl` must be on the PATH that Zellij was started with. The keys do nothing in locked mode.

---

## Repo sidebar (left of the dashboard)

Lists the repos under `repos:` in `config.yaml`. The four panes show **one repo at a time**, the one marked `●`. The first repo is selected when a dashboard opens. Each dashboard has its own selection.

| Key | Does |
|---|---|
| `↑`/`↓` or `k`/`j` | Move |
| `enter` or `space` | Select the repo. All four panes clear and refetch for it, and their titles show it (`My PRs · name`) |
| `/` | Filter repos |
| `q` / `ctrl+c` | Quit the sidebar |

---

## Keys in every pane

These work in all four panes. Click a pane, or use the focus keys in [Useful Zellij built-ins](#useful-zellij-built-ins), to focus it.

### Navigation

| Key | Does |
|---|---|
| `↑` / `k` | Move up |
| `↓` / `j` | Move down |
| `←` / `pgup` | Previous page |
| `→` / `pgdn` | Next page |
| `home` | Jump to the first item |
| `end` | Jump to the last item |

### Items

| Key | Does |
|---|---|
| `enter` | Show the selected item's details |
| `o` | Open the selected item on GitHub in your local browser |
| `/` | Filter the list (see [Filtering](#filtering)) |

### Pane

| Key | Does |
|---|---|
| `g` | Refresh this pane now |
| `ctrl+r` | Refresh this pane now. Works in **every** mode (details, prompts, filtering) without leaving it |
| `?` | Show or hide all keys for this pane |
| `q` | Quit this pane. Clears its status indicator |
| `ctrl+c` | Quit this pane from any mode |

Panes also refresh on their own every 5 minutes (the `poll_interval` setting).

---

## Quick actions per pane

Each action applies to the **selected** item. If an action doesn't fit that item (for example rerunning a successful run), the footer says so and nothing happens.

**Confirm** means a `[y/N]` prompt appears first. **Text** means you're asked to type something; *required* text can't be left empty.

### My PRs

| Key | Action | Applies to | Confirm | Text |
|---|---|---|---|---|
| `v` | View changes | Any PR | — | — |
| `y` | Copy branch name to clipboard | Any PR | — | — |
| `m` | Merge, using `merge_method` (default squash) | Non-draft PRs without conflicts | ✔ | — |
| `d` | Toggle draft / ready for review | Any PR | ✔ | — |

The clipboard copy uses OSC 52, so it reaches the clipboard of the terminal you're using.

### My Actions

| Key | Action | Applies to | Confirm | Text |
|---|---|---|---|---|
| `r` | Rerun failed jobs | Failed runs (failure, timed out, startup failure) | — | — |
| `R` | Rerun all jobs | Finished runs | ✔ | — |
| `x` | Cancel run | Queued or running runs | ✔ | — |

### Approval Requests

| Key | Action | Applies to | Confirm | Text |
|---|---|---|---|---|
| `v` | View changes | PR review requests | — | — |
| `a` | Approve | PR review requests and deployment gates | — | Message, *required* |
| `c` | Request changes | PR review requests | — | Message, *required* |
| `r` | Comment | PR review requests | — | Comment, *required* |
| `x` | Reject deployment | Deployment gates | — | Reason, *required* |

### Mentions

| Key | Action | Applies to | Confirm | Text |
|---|---|---|---|---|
| `r` | Reply with a comment, then mark it read | Mentions on issues and PRs | — | Reply, *required* |
| `m` | Mark as read | Any mention | — | — |

After an action that changes something on GitHub, the pane refreshes automatically.

---

## Prompts and the details view

Actions that need confirmation or a message open a **modal** that floats over the pane. The pane behind it dims to a single faint color, and the modal has a rounded teal border.

### Confirm modal

Confirm-only actions (merge `m`, toggle draft `d`, rerun all `R`, cancel `x` in Actions) show a modal with the question.

| Key | Does |
|---|---|
| `y` / `Y` | Confirm |
| `n` / `N` / `esc` / `q` | Cancel |

### Message modal

Actions that need a message (approve `a`, request changes `c`, comment `r`, reject deploy `x` in Approvals; reply `r` in Mentions) show a modal whose title is the confirmation question. Inside it are the prompt label and a multi-line message box. **Submitting the message is the confirmation**; there is no separate y/N step.

| Key | Does |
|---|---|
| `enter` | Submit the message. If the message is required and empty, the modal shows an error and stays open |
| `alt+enter` / `ctrl+j` | Insert a new line in the message |
| `esc` | Cancel |
| `←` / `→`, `ctrl+a` / `ctrl+e`, `backspace` | Standard editing |

While a modal is open, the footer shows `<action> · <item subtitle>`. `ctrl+r` refresh and `ctrl+c` quit work from any modal.

### Details view (`enter` on an item)

| Key | Does |
|---|---|
| `↑` / `k`, `↓` / `j` | Scroll a line |
| `pgup` / `b`, `pgdn` / `f` / `space` | Scroll a page |
| `u` / `ctrl+u`, `d` / `ctrl+d` | Scroll half a page |
| `o` | Open on GitHub |
| `esc` / `q` / `enter` / `backspace` | Back to the list |

Workflow runs and deployment gates show their exact progress (`Progress: N%`) here.

---

## PR review view

The `v` action on a PR in My PRs or Approval Requests opens a full-screen review view: file tree, diffs, timeline, and in-place reviews. Inside Zellij it opens in a **new tab** named `PR #N`. Outside Zellij it runs full-screen in the current terminal and returns you to the pane when you quit.

You can also run it from the command line: `ghctrl review owner/repo 123`, `owner/repo#123`, or paste a full PR URL.

The view has two tabs:

- **Files (default, `2`)**: file tree on the left, unified diff with line numbers on the right. Under 100 columns the tree takes the full width; press `enter` on a file to open the diff full-width, `esc` to return.
- **Updates (`1`)**: checks summary (failing checks listed by name) and a timeline of commits, force-pushes, reviews, comments, review requests, and ready-for-review events (newest first). Entries after your last review are marked **NEW**.

### Global

| Key | Does |
|---|---|
| `q` / `ctrl+c` | Quit (closes the tab if inside Zellij) |
| `g` / `ctrl+r` | Refresh |
| `1` | Switch to Updates tab |
| `2` | Switch to Files tab |
| `o` | Open on GitHub; on Files tab jumps to the selected file's anchor |
| `a` | Approve (opens review modal) |
| `c` | Request changes (opens review modal) |
| `r` | Comment (opens review modal) |

### Files: tree

| Key | Does |
|---|---|
| `↑` / `k`, `↓` / `j` | Move up/down |
| `pgup`, `pgdn` | Page up/down |
| `home`, `end` | Jump to first/last row |
| `←` / `h`, `→` / `l` | Collapse/expand directory |
| `enter` / `space` | Open file in diff (or expand/collapse directory) |
| `tab` | Switch focus to diff (wide layout only) |
| `n` | Next file |
| `p` | Previous file |
| `x` | Mark file viewed/unviewed (syncs to GitHub) |
| `esc` | Quit |

### Files: diff

| Key | Does |
|---|---|
| `↑` / `↓` | Scroll |
| `]` | Next hunk |
| `[` | Previous hunk |
| `w` | Toggle line wrap |
| `n` | Next file |
| `p` | Previous file |
| `x` | Mark file viewed/unviewed |
| `tab` / `shift+tab` | Switch focus to tree |
| `esc` / `backspace` | Switch focus to tree |

### Updates

| Key | Does |
|---|---|
| `↑` / `↓` | Scroll |
| `esc` | Quit |

### Review modal (`a` / `c` / `r`)

The modal title shows what review event will be submitted (Approve, Request changes, Comment). A message is **required** for all three.

| Key | Does |
|---|---|
| `enter` | Submit review |
| `alt+enter` | Insert new line |
| `esc` | Cancel |

---

## Filtering

| Key | Does |
|---|---|
| `/` | Start typing a filter (fuzzy match on title and subtitle) |
| `enter` / `tab` / `↑` / `↓` | Keep the filter and go back to the list |
| `esc` | While typing: cancel. Once applied: clear the filter |

While you're typing a filter, letter keys go into the filter, so `q`, `g`, `o` and quick actions don't fire. `ctrl+r` and `ctrl+c` still work.

---

## Zellij commands

Run these from any shell:

| Command | Does |
|---|---|
| `ghctrl dashboard` | Open the GitHub tab (repo sidebar + 4 panes). Outside Zellij, starts a session with the dashboard layout |
| `ghctrl refresh` | Refresh all ghctrl panes in the current Zellij session |
| `zellij --layout ghctrl` | Start a new Zellij session with the dashboard |
| `zellij run -- ghctrl pane <section>` | Run one pane in a new Zellij pane. Sections: `prs`, `actions`, `approvals`, `mentions` |

Inside a session, `zellij action new-tab --layout ghctrl` adds the dashboard as a tab. Run `ghctrl zellij-snippet` for the setup steps.

---

## Command line

| Command | Does |
|---|---|
| `ghctrl pane <section> [--group id]` | Run one pane in the current terminal (`prs`, `actions`, `approvals`, `mentions`). It shows the repo selected in the sidebar of the same `--group` (default `default`), or the first configured repo |
| `ghctrl sidebar [--group id]` | Run the repo sidebar. Selecting a repo re-scopes every pane in the same group |
| `ghctrl list <section>` | Print a section as plain text and exit, with progress as `[N%]` and the computed status. Good for checking auth and config |
| `ghctrl review <owner/repo> <number>` | Review a PR: updates, file tree, diffs. Also accepts `owner/repo#N` or a PR URL |
| `ghctrl dashboard` | Open the dashboard in a new **GitHub** tab, or start a Zellij session with it outside Zellij |
| `ghctrl layout [--group id]` | Print the dashboard KDL layout (uses `ghctrl` from PATH). Without `--group`, panes follow the `default` group |
| `ghctrl refresh` | Refresh every ghctrl pane in the current Zellij session |
| `ghctrl zellij-snippet` | Print the setup steps and the keybindings |
| `ghctrl version` | Print the version |
| `ghctrl help` | Print usage |

From the repo: `make install` installs the binary, and `make zellij-install` writes the dashboard layout to `~/.config/zellij/layouts/ghctrl.kdl`.

---

## Useful Zellij built-ins

These are Zellij's default keys, not ghctrl's. They may differ if your Zellij config changes them.

| Shortcut | Does |
|---|---|
| `Alt ←/→/↑/↓` | Focus the pane in that direction |
| `Ctrl p`, then `f` | Zoom the current pane to fill the tab (press again to restore) |
| `Ctrl t`, then `h` / `l` | Previous / next tab |
| `Ctrl g` | Lock or unlock Zellij (`Alt g` and `Alt r` don't work while locked) |
