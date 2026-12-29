import { Anchor } from 'lucide-react'
import type { ReactNode } from 'react'

import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'

/**
 * The page of someone who is not in yet. The identity provider's sign-in pages
 * share its look: the colours and images are in server/internal/iam/brand.go.
 */
export function WelcomePage({
  title,
  text,
  logo,
  children,
}: {
  title: string
  text?: string
  /** Of the server it is about, instead of Ahoy's. */
  logo?: ReactNode
  children: ReactNode
}) {
  return (
    <div className="flex min-h-screen items-center justify-center bg-sidebar p-6">
      <Card className="w-full max-w-sm gap-6 py-8">
        <CardHeader className="px-8">
          {logo ? (
            <div className="mb-4">{logo}</div>
          ) : (
            <span className="mb-4 grid size-9 place-items-center rounded-lg bg-primary text-primary-foreground">
              <Anchor className="size-5" aria-hidden />
            </span>
          )}
          <CardTitle className="text-lg leading-6">{title}</CardTitle>
          {text && <CardDescription>{text}</CardDescription>}
        </CardHeader>
        <CardContent className="space-y-4 px-8">{children}</CardContent>
      </Card>
    </div>
  )
}
