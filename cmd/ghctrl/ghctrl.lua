-- ghctrl: GitHub dashboard for Rex.
-- Load from ~/.config/rex/init.lua:
--   dofile(os.getenv("HOME") .. "/.config/ghctrl/ghctrl.lua")
--
-- Actions:
--   gh_dashboard            open a "GitHub" window with four panes (2x2)
--   gh_pane section=<name>  split the focused block with one pane
--   gh_refresh              refresh every ghctrl pane in this session (shift+cmd+r)
-- Sections: prs, actions, approvals, mentions

local home = os.getenv("HOME") or ""
-- Login shells read PATH from profile files; prepend common install dirs too.
local path_prepend = { home .. "/.local/bin", home .. "/go/bin", "/opt/homebrew/bin", "/usr/local/bin" }

local function pane(section)
  return rex.layout.block{
    flavor = "com.superlogical.terminal.shell",
    options = {
      command = { "ghctrl", "pane", section },
      path_prepend = path_prepend,
    },
  }
end

rex.action{
  name = "gh_dashboard",
  title = "GitHub Dashboard",
  run = function(ctx)
    local layout = rex.layout.vertical(0.5,
      rex.layout.horizontal(0.5, pane("prs"), pane("actions")),
      rex.layout.horizontal(0.5, pane("approvals"), pane("mentions")))
    local w, err = rex.session.new_window{ layout = layout, window_label = "GitHub" }
    if err ~= nil then error(err, 0) end
    return w
  end,
}

rex.action{
  name = "gh_pane",
  title = "GitHub Pane",
  args = { section = "string?" },
  run = function(ctx, args)
    local section = args and args.section
    if section == nil or section == "" then
      section = rex.ui.pick{
        title = "GitHub pane",
        items = {
          { id = "prs", title = "My PRs" },
          { id = "actions", title = "My Actions" },
          { id = "approvals", title = "Approval Requests" },
          { id = "mentions", title = "Mentions" },
        },
      }
      if section == nil then return end
    end
    local r, err = rex.session.new_split{
      anchor_id = ctx.block_id,
      direction = "horizontal",
      side = "after",
      layout = pane(section),
      focus = true,
    }
    if err ~= nil then error(err, 0) end
    return r
  end,
}

-- ctrl+r; Lua 5.1 has no \x escapes, so use the decimal form.
local REFRESH_KEY = "\018"

local function terminal(ctx, method, block_id, args)
  return rex.call("com.superlogical.terminal." .. method, {
    session_id = ctx.session_id, block_id = block_id, args = args or {},
  })
end

rex.action{
  name = "gh_refresh",
  title = "GitHub: Refresh Panes",
  run = function(ctx)
    local view, err = rex.session.view{}
    if err ~= nil then error(err, 0) end
    local refreshed = 0
    for _, w in ipairs(view.windows or {}) do
      for _, layer in ipairs(w.layers or {}) do
        for _, b in ipairs(layer.blocks or {}) do
          if b.flavor == "com.superlogical.terminal.shell" then
            -- Only type into blocks whose foreground program is ghctrl, so a
            -- shell or editor elsewhere never receives a stray ctrl+r.
            local p = terminal(ctx, "process", b.block_id)
            if p and p.foreground and p.foreground.name == "ghctrl" then
              local _, werr = terminal(ctx, "write", b.block_id, { data = REFRESH_KEY })
              if werr == nil then refreshed = refreshed + 1 end
            end
          end
        end
      end
    end
    return { refreshed = refreshed }
  end,
}

-- shift+cmd+g also overrides Rex's default Go to Directory / Find Previous.
rex.bind("shift+cmd+g", "gh_dashboard")
rex.bind("shift+cmd+r", "gh_refresh")
