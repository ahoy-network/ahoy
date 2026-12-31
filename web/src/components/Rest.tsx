import { createElement, type ComponentProps, type ComponentType } from 'react'

import { Button } from '@/components/ui/button'
import { rest } from '@/lib/parts'
import type * as Pages from '@/pages/rest'

type Parts = typeof Pages
type Props = { [P in keyof Parts]: { part: P } & ComponentProps<Parts[P]> }[keyof Parts]

/** A page that comes after the first ones. */
export function Rest({ part, ...props }: Props) {
  const { value, failed } = rest.useIt()
  if (value) return createElement(value[part] as ComponentType<object>, props)
  if (!failed) {
    return (
      <p role="status" className="p-5 text-muted-foreground">
        Loading…
      </p>
    )
  }
  return (
    <div className="space-y-3 p-5">
      <p role="alert">This page could not be loaded. There may be no connection, or a new version of Ahoy.</p>
      <Button variant="outline" onClick={() => window.location.reload()}>
        Reload
      </Button>
    </div>
  )
}
