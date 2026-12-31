import { ChevronLeft, ChevronRight, Download, X } from 'lucide-react'
import { lazy, Suspense, useLayoutEffect, useRef, useState } from 'react'

import type { FileInfo } from '@/lib/api'
import { usePulled } from '@/lib/drag'
import { isPicture, sizeText } from '@/lib/files'
import { cn } from '@/lib/utils'

const PdfPages = lazy(() => import('@/components/PdfPages'))

const button =
  'grid size-10 shrink-0 place-items-center rounded-full hover:bg-white/15 focus-visible:outline-white finger:size-11 [&_svg]:size-5'

/** A PDF, or pictures one goes through with the arrows or a finger, over the whole screen. Pulling it down closes it. */
export function Viewer({
  files,
  start = 0,
  url,
  onClose,
}: {
  files: FileInfo[]
  /** Which one is seen first. */
  start?: number
  url: (id: string) => string
  onClose: () => void
}) {
  const [at, setAt] = useState(start)
  const strip = useRef<HTMLUListElement>(null)
  const { dialog, close } = usePulled(onClose)
  const file = files[at]
  const go = (to: number) => {
    if (!files[to]) return
    setAt(to)
    const el = strip.current
    if (el) el.scrollLeft = to * el.clientWidth
  }

  useLayoutEffect(() => {
    const el = strip.current
    if (el) el.scrollLeft = start * el.clientWidth
  }, [start])

  if (!file) return null
  const src = url(file.id)
  return (
    <dialog
      ref={dialog}
      tabIndex={-1}
      // A finger that stays on it does not open the actions of the message.
      data-no-hold
      aria-label={file.name}
      className="fixed inset-0 m-0 h-dvh max-h-none w-screen max-w-none animate-appear flex-col overflow-hidden bg-neutral-950 text-white antialiased outline-none select-auto [-webkit-touch-callout:default] backdrop:bg-black backdrop:opacity-[calc(1-var(--pulled))] open:flex"
      onClose={onClose}
      onKeyDown={(e) => {
        const step = { ArrowLeft: -1, ArrowRight: 1 }[e.key]
        if (!step || !isPicture(file)) return
        e.preventDefault()
        go(at + step)
      }}
    >
      <header className="flex shrink-0 items-center gap-1 pt-[calc(var(--above)+4px)] pr-[calc(env(safe-area-inset-right)+8px)] pb-1 pl-[calc(env(safe-area-inset-left)+16px)]">
        <div className="mr-auto min-w-0">
          <p className="truncate text-sm font-medium">{file.name}</p>
          <p className="text-xs text-white/70 tabular-nums">
            {files.length > 1 && `${at + 1} of ${files.length} · `}
            {sizeText(file.size)}
          </p>
        </div>
        <a href={src} download={file.name} aria-label={`Download ${file.name}`} title="Download" className={button}>
          <Download aria-hidden />
        </a>
        <button type="button" aria-label="Close" className={button} onClick={() => close()}>
          <X aria-hidden />
        </button>
      </header>
      {isPicture(file) ? (
        <div className="relative min-h-0 flex-1 pb-(--below)">
          <ul
            ref={strip}
            className="flex h-full snap-x snap-mandatory overflow-x-auto overscroll-contain [scrollbar-width:none]"
            onScroll={(e) => {
              const { scrollLeft, clientWidth } = e.currentTarget
              if (clientWidth) setAt(Math.min(files.length - 1, Math.max(0, Math.round(scrollLeft / clientWidth))))
            }}
          >
            {files.map((f, i) => (
              <li
                key={f.id}
                className="flex h-full w-full shrink-0 snap-center snap-always items-center justify-center"
                // Beside the picture, as beside a window.
                onClick={(e) => {
                  if (e.target === e.currentTarget) close()
                }}
              >
                {Math.abs(i - at) <= 1 && (
                  <img src={url(f.id)} alt={f.name} aria-hidden={i !== at} className="max-h-full max-w-full object-contain" />
                )}
              </li>
            ))}
          </ul>
          {at > 0 && <Arrow to="Previous" onClick={() => go(at - 1)} />}
          {at < files.length - 1 && <Arrow to="Next" onClick={() => go(at + 1)} />}
        </div>
      ) : (
        <Suspense
          fallback={
            <p role="status" className="grid flex-1 place-items-center text-white/70">
              Opening…
            </p>
          }
        >
          <PdfPages src={src} name={file.name} />
        </Suspense>
      )}
    </dialog>
  )
}

/** On a phone the finger does it. */
function Arrow({ to, onClick }: { to: 'Previous' | 'Next'; onClick: () => void }) {
  const Icon = to === 'Next' ? ChevronRight : ChevronLeft
  return (
    <button
      type="button"
      aria-label={to}
      className={cn(button, 'absolute top-1/2 -translate-y-1/2 bg-neutral-800 pointer-coarse:hidden', to === 'Next' ? 'right-4' : 'left-4')}
      onClick={onClick}
    >
      <Icon aria-hidden />
    </button>
  )
}
