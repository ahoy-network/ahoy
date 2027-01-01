import type { OfferedTool, ToolAction, ToolMode } from '@/lib/api'

export const toolCatalogKey = ['admin', 'tools', 'catalog'] as const
export const serverToolsKey = ['admin', 'tools'] as const
/** What each bot has. The notice about one's agents brings how it went. */
export const everyBotToolsKey = ['bot-tools'] as const
export const botToolsKey = (bot: string) => [...everyBotToolsKey, bot] as const

/** What a bot has to be given to use it. */
export function needs({ asks, sign_in }: Pick<OfferedTool, 'asks' | 'sign_in'>): string {
  if (sign_in) {
    if (asks.length === 0) return 'Needs an account'
    if (asks.every((a) => a.type === 'secret')) return asks.some((a) => a.required) ? 'Needs an account or a key' : 'An account or a key is optional'
  }
  if (asks.length === 0) return 'Needs no key'
  const keys = asks.every((a) => a.type === 'secret')
  if (asks.some((a) => a.required)) return keys ? 'Needs a key' : 'Needs some settings'
  return keys ? 'Its key is optional' : 'Its settings are optional'
}

/** What a bot may do with a tool in general. */
export const MODES: { value: ToolMode; label: string; short: string; hint: (bot: string) => string }[] = [
  { value: 'ask', label: 'Ask me before changes', short: 'Asks before changes', hint: (bot) => `${bot} reads on its own. Before it creates, changes or deletes something, you approve it.` },
  { value: 'read', label: 'Only read', short: 'Only reads', hint: (bot) => `${bot} cannot change anything there, and does not ask to.` },
  { value: 'free', label: 'Everything on its own', short: 'Does everything on its own', hint: (bot) => `${bot} also creates, changes and deletes, without asking anyone.` },
]

/** create_issue, as people write it. */
export function nameOfAction(a: Pick<ToolAction, 'name' | 'title'>): string {
  if (a.title) return a.title
  const words = a.name.replace(/([a-z0-9])([A-Z])/g, '$1 $2').replace(/[_.-]+/g, ' ').toLowerCase()
  return words.charAt(0).toUpperCase() + words.slice(1)
}

/** Ana, Bob and Carl. */
export const together = (names: string[]) => (names.length < 2 ? names.join('') : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`)

export const EXAMPLE = `{
  "name": "com.example/warehouse",
  "title": "Warehouse",
  "description": "Stock and orders of our warehouse.",
  "version": "1.0.0",
  "remotes": [
    {
      "type": "streamable-http",
      "url": "https://warehouse.example.com/mcp",
      "headers": [
        {
          "name": "X-Api-Key",
          "description": "Ask the warehouse team for one.",
          "isRequired": true,
          "isSecret": true
        }
      ]
    }
  ]
}`
