/** The programs that have a plugin of Ahoy, which this server gives. */
export type PluginProgram = 'claude' | 'codex'

/**
 * What to paste in a terminal to connect one with its plugin. With `replacing`
 * it also takes out what the ahoy program put there, because one of the two
 * would hide the other. That goes before the sign-in, which Codex refuses while
 * the other is there.
 */
export function pluginCommand(program: PluginProgram, replacing: boolean): string {
  const repo = `${window.location.origin}/plugins.git`
  if (program === 'codex') {
    const remove = replacing ? 'codex mcp remove ahoy && ' : ''
    return `codex plugin marketplace add ${repo} && codex plugin add ahoy@ahoy-server && ${remove}codex mcp login ahoy`
  }
  const signIn = 'claude mcp login plugin:ahoy:ahoy'
  // Claude Code fails when there is nothing to take out.
  const last = replacing ? `{ claude plugin uninstall ahoy@ahoy >/dev/null 2>&1; ${signIn}; }` : signIn
  return `claude plugin marketplace add ${repo} && claude plugin install ahoy@ahoy-server && ${last}`
}
