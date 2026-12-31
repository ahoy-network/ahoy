import { onWindows } from '@/lib/install'

/** The programs that have a plugin of Ahoy, which this server gives. */
export type PluginProgram = 'claude' | 'codex'

/**
 * What to paste in a terminal to connect one with its plugin. With `replacing`
 * it also takes out what the ahoy program put there, because one of the two
 * would hide the other. That goes before the sign-in, which Codex refuses while
 * the other is there.
 */
export function pluginCommand(program: PluginProgram, replacing: boolean, windows = onWindows()): string {
  const repo = `${window.location.origin}/plugins.git`
  if (windows) {
    // The PowerShell of Windows has no &&, and goes on after what fails.
    return (
      program === 'codex'
        ? [
            `codex plugin marketplace add ${repo}`,
            'codex plugin add ahoy@ahoy-server',
            replacing && 'codex mcp remove ahoy',
            'codex mcp login ahoy',
          ]
        : [
            `claude plugin marketplace add ${repo}`,
            'claude plugin install ahoy@ahoy-server',
            replacing && 'claude plugin uninstall ahoy@ahoy',
            'claude mcp login plugin:ahoy:ahoy',
          ]
    )
      .filter(Boolean)
      .join('; ')
  }
  if (program === 'codex') {
    const remove = replacing ? 'codex mcp remove ahoy && ' : ''
    return `codex plugin marketplace add ${repo} && codex plugin add ahoy@ahoy-server && ${remove}codex mcp login ahoy`
  }
  const signIn = 'claude mcp login plugin:ahoy:ahoy'
  // Claude Code fails when there is nothing to take out.
  const last = replacing ? `{ claude plugin uninstall ahoy@ahoy >/dev/null 2>&1; ${signIn}; }` : signIn
  return `claude plugin marketplace add ${repo} && claude plugin install ahoy@ahoy-server && ${last}`
}
