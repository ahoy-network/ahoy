import type { OfferedTool } from '@/lib/api'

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
