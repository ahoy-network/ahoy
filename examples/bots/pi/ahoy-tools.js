// Pi keeps the tools of MCP servers out of sight until its model looks for them.
// Those of Ahoy are how the bot answers, so they are always there.
const OURS = 'mcp__ahoy__'
const WAIT = 10_000 // milliseconds

export default function (pi) {
  pi.on('before_agent_start', async () => {
    const ours = () => pi.getAllTools().map((t) => t.name).filter((name) => name.startsWith(OURS))
    // They arrive when Pi has connected, a moment after the session starts.
    for (const end = Date.now() + WAIT; !ours().length && Date.now() < end; ) await new Promise((ok) => setTimeout(ok, 50))
    pi.setActiveTools([...new Set([...pi.getActiveTools(), ...ours()])])
  })
}
