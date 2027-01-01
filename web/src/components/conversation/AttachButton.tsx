import { Camera, File as Document, Image, Paperclip, Plus, type LucideIcon } from 'lucide-react'
import { useRef, useState } from 'react'

import { Sheet } from '@/components/Sheet'
import { Button } from '@/components/ui/button'
import { useTouch } from '@/lib/media'

// Named one by one, so that an iPhone turns its own format of photos into one that every browser draws.
const PHOTOS = 'image/jpeg,image/png,image/gif,image/webp,video/*'

/** Chooses files. A phone keeps its photos, its camera and its documents in different places, so there one says which. */
export function AttachButton({
  title,
  disabled,
  className,
  onChoose,
}: {
  title: string
  disabled: boolean
  className?: string
  onChoose: (files: File[]) => void
}) {
  const touch = useTouch()
  const [asking, setAsking] = useState(false)
  const any = useRef<HTMLInputElement>(null)
  const photos = useRef<HTMLInputElement>(null)
  const camera = useRef<HTMLInputElement>(null)
  const field = {
    type: 'file',
    hidden: true,
    onChange: (e: React.ChangeEvent<HTMLInputElement>) => {
      const chosen = [...(e.target.files ?? [])]
      e.target.value = '' // so that choosing the same file again counts
      onChoose(chosen)
    },
  }
  const choose = (from: typeof any) => {
    from.current?.click()
    setAsking(false)
  }
  return (
    <>
      <Button
        type="button"
        variant="ghost"
        size="icon"
        aria-label="Attach files"
        title={title}
        disabled={disabled}
        className={className}
        onClick={() => (touch ? setAsking(true) : any.current?.click())}
      >
        {touch ? <Plus aria-hidden /> : <Paperclip aria-hidden />}
      </Button>
      <input ref={any} {...field} multiple aria-label="Files" />
      <input ref={photos} {...field} multiple accept={PHOTOS} aria-label="Photos" />
      <input ref={camera} {...field} accept="image/*" capture="environment" aria-label="Camera" />
      {asking && (
        <Sheet title="Attach" onClose={() => setAsking(false)}>
          <ul className="grid grid-cols-3 gap-2 px-4 pt-1 pb-3">
            <From icon={Image} label="Photos" onClick={() => choose(photos)} />
            <From icon={Camera} label="Camera" onClick={() => choose(camera)} />
            <From icon={Document} label="Document" onClick={() => choose(any)} />
          </ul>
        </Sheet>
      )}
    </>
  )
}

function From({ icon: Icon, label, onClick }: { icon: LucideIcon; label: string; onClick: () => void }) {
  return (
    <li>
      <button type="button" className="flex w-full flex-col items-center gap-2 rounded-xl py-3 text-[15px] active:bg-hover" onClick={onClick}>
        <span className="grid size-14 place-items-center rounded-full bg-sunk">
          <Icon className="size-6" aria-hidden />
        </span>
        {label}
      </button>
    </li>
  )
}
