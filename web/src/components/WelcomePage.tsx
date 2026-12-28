import { Anchor } from 'lucide-react'
import type { ReactNode } from 'react'

import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'

/**
 * The page of someone who is not in yet. The identity provider's sign-in pages
 * share its look: the colours and images are in server/internal/iam/brand.go.
 */
export function WelcomePage({ title, text, children }: { title: string; text?: string; children: ReactNode }) {
  return (
    <div className="flex min-h-screen items-center justify-center bg-sidebar bg-[url(/sea.svg)] bg-cover bg-center p-6">
      <Card className="w-full max-w-sm gap-7 rounded-2xl py-10 shadow-lg">
        <CardHeader className="items-center px-8 text-center">
          <span className="mb-3 grid size-14 place-items-center rounded-2xl bg-primary text-primary-foreground">
            <Anchor className="size-7" aria-hidden />
          </span>
          <CardTitle className="text-2xl">{title}</CardTitle>
          {text && <CardDescription>{text}</CardDescription>}
        </CardHeader>
        <CardContent className="space-y-4 px-8">{children}</CardContent>
      </Card>
    </div>
  )
}
