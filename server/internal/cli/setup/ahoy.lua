-- Connects rness to Ahoy and wakes the session attached to a workspace when it
-- gets a message. Written by `ahoy setup`, which replaces it as a whole.
local ahoy = {{exe}}
local chats = {{chats}}

-- The connection belongs to the host and outlives a reload of this file, so
-- what goes with it does too.
local state = _G.__ahoy
if not state then
  local name = "rness-" .. os.time() .. "-" .. (tostring({}):match("0x(%x+)") or "0")
  state = { wake = chats .. "/" .. name .. ".wake" }
  _G.__ahoy = state
end
state.file = state.file or (state.wake:gsub("%.wake$", ".state"))
state.turns = state.turns or {} -- the sessions in the middle of a turn
state.held = state.held or {} -- the calls that have not started to run
state.shown = state.shown or (state.wake:gsub("%.wake$", ".session"))
state.live = state.live or { what = "", since = 0, text = {}, size = 0 }

local connected = false
for _, name in ipairs(rness.mcp.servers()) do
  connected = connected or name == "ahoy"
end
if not connected then
  rness.mcp.connect({
    name = "ahoy",
    command = ahoy,
    args = { "mcp", "--wake-file", state.wake, "--state-file", state.file, "--rness-session", state.shown, "--direct", rness.session.steer and "--steer" or nil },
    background = true,
  })
end

-- One process may hold several sessions: the one that attached is the one to wake.
rness.hook.on("tool_result", { match = "mcp__ahoy__(attach|detach)_workspace" }, function(ev)
  if ev.result.is_error then return end
  if ev.tool == "mcp__ahoy__attach_workspace" then
    if state.session ~= ev.session then
      state.live = { what = "", since = 0, text = {}, size = 0 }
    end
    state.session = ev.session
  elseif state.session == ev.session then
    state.session, state.held = nil, {}
  end
end)

-- `ahoy mcp` leaves the notice, or what the owner wrote in Ahoy, in the file, and
-- takes it for given once the file is gone. A busy session keeps it for the next
-- look. The file beside it says which session has it.
rness.timer.every(1, function()
  if not state.session or not rness.fs.exists(state.wake) then return end
  local text = rness.fs.read(state.wake)
  local ok, err = pcall(rness.session.send, state.session, text)
  if ok then
    rness.fs.write(state.wake .. ".by", state.session)
    os.remove(state.wake)
  elseif not tostring(err):find("session is busy", 1, true) then
    rness.log.warn("ahoy: the session could not be woken: " .. tostring(err))
  end
end)

-- What the owner chose not to leave waiting joins the turn that runs, or starts one.
rness.timer.every(1, function()
  local now = state.wake .. ".now"
  if not state.session or not rness.session.steer or not rness.fs.exists(now) then return end
  local ok, err = pcall(rness.session.steer, state.session, rness.fs.read(now))
  if ok then
    rness.fs.write(now .. ".by", state.session)
    os.remove(now)
  else
    rness.log.warn("ahoy: the session could not be told: " .. tostring(err))
  end
end)

-- What the session is doing goes in another file. rness does not say when it
-- asks the person for permission, but it asks between pre_tool and tool_execute,
-- where a call spends no time otherwise. The tools that ask something wait while
-- they run.
local asks = { AskUser = true, exit_plan_mode = true }

local function ours(ev)
  if ev.session == state.session then return true end
  for _, id in ipairs(ev.lineage or {}) do
    if id == state.session then return true end
  end
  return false
end

rness.hook.on("turn_start", function(ev) state.turns[ev.session] = true end)
rness.hook.on("turn_end", function(ev)
  state.turns[ev.session] = nil
  if ev.session == state.session then state.held = {} end
end)
rness.hook.on("pre_tool", function(ev, next)
  if state.session and ours(ev) then
    state.held[ev.call] = { looks = 0, asks = asks[ev.tool] }
  end
  return next()
end)
rness.hook.on("tool_execute", function(ev, next)
  local call = state.held[ev.call]
  if call and not call.asks then state.held[ev.call] = nil end
  return next()
end)
rness.hook.on("tool_result", function(ev) state.held[ev.call] = nil end)

rness.timer.every(1, function()
  if not state.session then
    state.doing = nil
    return
  end
  local doing = state.turns[state.session] and "working" or "idle"
  for _, call in pairs(state.held) do
    call.looks = call.looks + 1
    if call.asks or call.looks > 2 then doing = "waiting" end
  end
  if doing ~= state.doing then
    rness.fs.write(state.file, doing)
    state.doing = doing
  end
end)

-- What the session does this moment is not in its log, so it goes in one more
-- file for `ahoy mcp` to read with it, and only while its owner is looking.
local most = 64 * 1024

local function now(what)
  local live = state.live
  if live.what ~= what then live.what, live.since = what, os.time() end
end

local function blank()
  state.live.text, state.live.size = {}, 0
end

rness.hook.on("frame", function(f)
  if not state.session or f.session ~= state.session then return end
  local live = state.live
  if f.type == "delta" then
    if f.chunk.d == "thinking" then
      now("thinking")
    elseif f.chunk.d == "text" then
      now("writing")
      if live.size < most then
        live.text[#live.text + 1] = f.chunk.t
        live.size = live.size + #f.chunk.t
      end
    end
  elseif f.type == "step_started" then
    blank()
    now("thinking")
  elseif f.type == "step_committed" or f.type == "tool_started" or f.type == "turn_idle" then
    blank()
    now("")
  elseif f.type == "compaction_started" then
    now("compacting")
  elseif f.type == "compaction_finished" then
    now("")
  end
end)

rness.timer.every(1, function()
  if not state.session or not rness.fs.exists(state.shown .. ".watched") then return end
  local live = state.live
  local part = state.shown .. ".part"
  rness.fs.write(part, rness.json.encode({
    session = state.session, what = live.what, since = live.since, text = table.concat(live.text),
  }))
  os.rename(part, state.shown)
end)
