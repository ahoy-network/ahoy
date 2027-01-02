// Puts in the chat what its owner wrote to it in Ahoy, as if they had typed it.
// Written by `ahoy setup`, which replaces it as a whole.
const ahoy = {{exe}}

export function register(on) {
  on('session.start', async ($, e, next) => {
    if (e.isInteractive) $.clock.after(0, () => void listen($).catch(() => {}))
    return next(e)
  })
}

// `ahoy mcp` leaves the text in a file, and learns from another whether it is in
// the chat. This one says where they are.
async function listen($) {
  const { exitCode, stdout } = await $.process.run([ahoy, 'listen', '--steer'])
  const at = stdout.trim()
  if (exitCode !== 0 || !at) return
  // What waits until the chat is free, and what joins the turn that runs.
  const ways = [
    { text: at + '.say', said: at + '.said', wait: true, giving: '' },
    { text: at + '.now', said: at + '.nowsaid', wait: false, giving: '' },
  ]
  let looks = 0
  $.clock.every(1000, async () => {
    try {
      // Another `ahoy mcp` of the same chat has to know that this is here.
      if (++looks % 10 === 0 && !(await $.fs.exists(at + '.mod'))) await $.fs.write(at + '.mod', 'steers')
      for (const way of ways) {
        if (!(await $.fs.exists(way.text))) continue
        const text = await $.fs.read(way.text)
        await $.fs.remove(way.text)
        if (!text || text === way.giving) continue // it waits for its turn already
        way.giving = text
        void give($, way, text).finally(() => (way.giving = ''))
      }
    } catch {
      // it looks again
    }
  })
}

// Claude Code takes it once the chat is free or, without waiting, after the tool
// that runs. After the person stops a turn it
// takes nothing until they write there.
async function give($, way, text) {
  let said = 'in'
  try {
    if ((await $.prompt.submit({ text, asUser: true, wait: way.wait }))?.drop) said = 'no'
  } catch {
    said = 'no'
  }
  await $.fs.write(way.said, said).catch(() => {})
}
