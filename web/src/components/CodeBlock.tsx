import { lazy, Suspense } from 'react'

import { Button } from '@/components/ui/button'
import { useCopy } from '@/lib/copy'

// The colours of the code are not worth waiting for, nor failing for.
const Highlighted = lazy(() => import('@/components/Highlighted').catch(() => ({ default: Plain })))

const LONGEST = 6_000 // characters of code: colouring some languages takes the square of them

function Plain({ code }: { code: string; language: string }) {
  return code
}

/** Code, with its colours and a way to copy it. */
export function CodeBlock({ code, language }: { code: string; language: string }) {
  const { copied, copy } = useCopy()
  return (
    <div className="group/code relative rounded-md border bg-foreground/4">
      <Button
        variant="outline"
        size="sm"
        className="absolute top-1.5 right-1.5 opacity-0 group-hover/code:opacity-100 focus-visible:opacity-100 pointer-coarse:static pointer-coarse:ml-auto pointer-coarse:flex pointer-coarse:border-0 pointer-coarse:bg-transparent pointer-coarse:text-muted-foreground pointer-coarse:opacity-100"
        aria-label="Copy code"
        onClick={() => copy(code)}
      >
        {copied === undefined ? 'Copy' : copied ? 'Copied' : 'Not copied'}
      </Button>
      <pre className="overflow-x-auto px-3 py-2.5 font-mono text-[13px] leading-5 pointer-coarse:pt-0">
        <code>
          {language && code.length <= LONGEST ? (
            <Suspense fallback={code}>
              <Highlighted code={code} language={language} />
            </Suspense>
          ) : (
            code
          )}
        </code>
      </pre>
      <span role="status" className="sr-only">
        {copied === undefined ? '' : copied ? 'Code copied' : 'The browser did not allow copying it'}
      </span>
    </div>
  )
}
