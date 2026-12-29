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
            <img src="/favicon.svg" alt="" className="mb-4 size-9" />
          )}
          <CardTitle className="text-lg leading-6">{title}</CardTitle>
          {text && <CardDescription>{text}</CardDescription>}
        </CardHeader>
        <CardContent className="space-y-4 px-8">{children}</CardContent>
      </Card>
    </div>
  )
}
