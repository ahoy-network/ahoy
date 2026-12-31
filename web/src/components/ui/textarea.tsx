import * as React from 'react'

import { cn } from '@/lib/utils'

function Textarea({ className, ...props }: React.ComponentProps<'textarea'>) {
  return (
    <textarea
      data-slot="textarea"
      className={cn(
        'block w-full rounded-md border border-input bg-raised px-2.5 py-1.5 text-sm outline-none placeholder:text-faint focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:cursor-not-allowed disabled:opacity-50 finger:text-base',
        className,
      )}
      {...props}
    />
  )
}

export { Textarea }
