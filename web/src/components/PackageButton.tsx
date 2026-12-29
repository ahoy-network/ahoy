import { useMutation } from '@tanstack/react-query'
import { useRef, useState } from 'react'

import { FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import type { BotPackage } from '@/lib/api'
import { uploadPackage } from '@/lib/bots'

/** Asks for the zip of a bot and uploads it. */
export function PackageButton({ label, onReady }: { label: string; onReady: (pack: BotPackage) => unknown }) {
  const file = useRef<HTMLInputElement>(null)
  const [done, setDone] = useState(0)
  const upload = useMutation({
    mutationFn: async (chosen: File) => {
      setDone(0)
      await onReady(await uploadPackage(chosen, setDone))
    },
  })
  return (
    <div className="space-y-1.5">
      <Button type="button" variant="outline" size="sm" disabled={upload.isPending} onClick={() => file.current?.click()}>
        {upload.isPending ? `Uploading… ${Math.round(done * 100)}%` : label}
      </Button>
      <input
        ref={file}
        type="file"
        hidden
        accept=".zip,application/zip"
        aria-label={`${label}: file`}
        onChange={(e) => {
          const chosen = e.target.files?.[0]
          e.target.value = '' // so that choosing the same file again counts
          if (chosen) upload.mutate(chosen)
        }}
      />
      <FormError error={upload.error} />
    </div>
  )
}
