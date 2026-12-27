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

local connected = false
for _, name in ipairs(rness.mcp.servers()) do
  connected = connected or name == "ahoy"
end
if not connected then
  rness.mcp.connect({
    name = "ahoy",
    command = ahoy,
    args = { "mcp", "--wake-file", state.wake },
    background = true,
  })
end

-- One process may hold several sessions: the one that attached is the one to wake.
rness.hook.on("tool_result", { match = "mcp__ahoy__(attach|detach)_workspace" }, function(ev)
  if ev.result.is_error then return end
  if ev.tool == "mcp__ahoy__attach_workspace" then
    state.session = ev.session
  elseif state.session == ev.session then
    state.session = nil
  end
end)

-- `ahoy mcp` leaves the notice in the file, and takes it for given once the
-- file is gone. A busy session keeps it for the next look.
rness.timer.every(1, function()
  if not state.session or not rness.fs.exists(state.wake) then return end
  local text = rness.fs.read(state.wake)
  local ok, err = pcall(rness.session.send, state.session, text)
  if ok then
    os.remove(state.wake)
  elseif not tostring(err):find("session is busy", 1, true) then
    rness.log.warn("ahoy: the session could not be woken: " .. tostring(err))
  end
end)
