import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useCopy } from '@/lib/copy'

/** A link to share, which is not shown again. */
export function CopyLink({ url, label = 'Invitation link' }: { url: string; label?: string }) {
  const { copied, copy } = useCopy()
  return (
    <>
      <div className="flex gap-2">
        <Input readOnly aria-label={label} value={url} onFocus={(e) => e.target.select()} />
        <Button
          type="button"
          variant="outline"
          onClick={() => copy(url)}
        >
          {copied ? 'Copied' : 'Copy'}
        </Button>
      </div>
      {copied === false && <p>Your browser did not allow it: select the link and copy it.</p>}
    </>
  )
}
