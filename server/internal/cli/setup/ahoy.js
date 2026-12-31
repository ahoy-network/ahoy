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
  const { exitCode, stdout } = await $.process.run([ahoy, 'listen'])
  const at = stdout.trim()
  if (exitCode !== 0 || !at) return
  let giving = ''
  let looks = 0
  $.clock.every(1000, async () => {
    try {
      // Another `ahoy mcp` of the same chat has to know that this is here.
      if (++looks % 10 === 0 && !(await $.fs.exists(at + '.mod'))) await $.fs.write(at + '.mod', 'here')
      if (!(await $.fs.exists(at + '.say'))) return
      const text = await $.fs.read(at + '.say')
      await $.fs.remove(at + '.say')
      if (!text || text === giving) return // it waits for its turn already
      giving = text
      void give($, at, text).finally(() => (giving = ''))
    } catch {
      // it looks again
    }
  })
}

// Claude Code takes it once the chat is free. After the person stops a turn it
// takes nothing until they write there.
async function give($, at, text) {
  let said = 'in'
  try {
    if ((await $.prompt.submit({ text, asUser: true }))?.drop) said = 'no'
  } catch {
    said = 'no'
  }
  await $.fs.write(at + '.said', said).catch(() => {})
}
