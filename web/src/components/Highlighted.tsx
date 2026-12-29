import type { RootContent } from 'hast'
import { common, createLowlight } from 'lowlight'
import { useMemo, type ReactNode } from 'react'

const lowlight = createLowlight(common)

/** Code in colours, which index.css has. In a load of its own, because it is big. */
export default function Highlighted({ code, language }: { code: string; language: string }) {
  return useMemo(() => {
    const name = language.toLowerCase()
    return lowlight.registered(name) ? lowlight.highlight(name, code).children.map(paint) : code
  }, [code, language])
}

function paint(node: RootContent, i: number): ReactNode {
  if (node.type === 'text') return node.value
  if (node.type !== 'element') return null
  return (
    <span key={i} className={(node.properties.className as string[] | undefined)?.join(' ')}>
      {node.children.map(paint)}
    </span>
  )
}
