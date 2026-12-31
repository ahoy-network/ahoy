import { Minus, Plus } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'

import { openPdf, type Pdf } from '@/lib/pdf'

const ZOOMS = [1, 1.5, 2, 3]
const WIDEST = 900
const LETTER = 1.294 // height over width, until the first page tells

const round =
  'grid size-9 place-items-center rounded-full hover:bg-white/15 focus-visible:outline-white disabled:opacity-40 finger:size-11 [&_svg]:size-4'

/** The pages of a PDF, one under another. They are drawn as one gets to them. */
export default function PdfPages({ src, name }: { src: string; name: string }) {
  const [pdf, setPdf] = useState<Pdf>()
  const [failed, setFailed] = useState(false)
  const [shape, setShape] = useState(LETTER)
  const [width, setWidth] = useState(0)
  const [zoom, setZoom] = useState(0)
  const [page, setPage] = useState(1)
  const box = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const open = new AbortController()
    openPdf(src, open.signal)
      .then(async (found) => {
        const first = await found.shape(1)
        if (open.signal.aborted) return
        setShape(first)
        setPdf(found)
      })
      .catch(() => {
        if (!open.signal.aborted) setFailed(true)
      })
    return () => open.abort()
  }, [src])

  useEffect(() => {
    const el = box.current
    if (!el) return
    const measure = () => setWidth(Math.min(el.clientWidth - 16, WIDEST))
    measure()
    window.addEventListener('resize', measure)
    return () => window.removeEventListener('resize', measure)
  }, [])

  const onScroll = () => {
    const el = box.current
    if (!el || !pdf) return
    const middle = el.getBoundingClientRect().top + el.clientHeight / 2
    const passed = [...el.querySelectorAll('[data-page]')].filter((p) => p.getBoundingClientRect().top <= middle)
    setPage(Math.max(1, passed.length))
  }
  const zoomTo = (next: number) => {
    const el = box.current
    const was = el ? el.scrollTop / Math.max(1, el.scrollHeight) : 0
    setZoom(next)
    // One goes on where one was reading.
    requestAnimationFrame(() => {
      if (el) el.scrollTop = was * el.scrollHeight
    })
  }

  return (
    <div className="relative flex min-h-0 flex-1 flex-col">
      <div ref={box} tabIndex={0} aria-label={`Pages of ${name}`} role="region" className="min-h-0 flex-1 overflow-auto overscroll-contain outline-none" onScroll={onScroll}>
        {failed ? (
          <p role="alert" className="grid h-full place-items-center px-6 text-center text-white/80">
            This PDF cannot be shown here. Download it to open it.
          </p>
        ) : pdf ? (
          <ol className="mx-auto w-max min-w-full space-y-2 px-2 pt-1 pb-24">
            {Array.from({ length: pdf.pages }, (_, i) => (
              <Page key={i} pdf={pdf} number={i + 1} shape={shape} width={Math.max(1, width) * ZOOMS[zoom]!} />
            ))}
          </ol>
        ) : (
          <p role="status" className="grid h-full place-items-center text-white/70">
            Opening…
          </p>
        )}
      </div>
      {pdf && (
        <div className="absolute bottom-[calc(var(--below)+16px)] left-1/2 flex -translate-x-1/2 items-center rounded-full bg-neutral-800 p-1 shadow-lg">
          <button type="button" aria-label="Zoom out" className={round} disabled={zoom === 0} onClick={() => zoomTo(zoom - 1)}>
            <Minus aria-hidden />
          </button>
          <span className="px-2 text-[13px] whitespace-nowrap tabular-nums">
            {page} of {pdf.pages}
          </span>
          <button type="button" aria-label="Zoom in" className={round} disabled={zoom === ZOOMS.length - 1} onClick={() => zoomTo(zoom + 1)}>
            <Plus aria-hidden />
          </button>
        </div>
      )}
    </div>
  )
}

function Page({ pdf, number, shape: first, width }: { pdf: Pdf; number: number; shape: number; width: number }) {
  const place = useRef<HTMLLIElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const [near, setNear] = useState(false)
  const [shape, setShape] = useState(first)

  useEffect(() => {
    const el = place.current
    if (!el) return
    // What is far away is let go: a phone has little room for pictures.
    const watch = new IntersectionObserver(([e]) => setNear(!!e?.isIntersecting), { root: el.closest('[role=region]'), rootMargin: '100% 0px' })
    watch.observe(el)
    return () => watch.disconnect()
  }, [])

  useEffect(() => {
    if (!near || !canvas.current) return
    const drawing = new AbortController()
    pdf
      .shape(number)
      .then((s) => {
        if (drawing.signal.aborted || !canvas.current) return
        setShape(s)
        return pdf.draw(number, canvas.current, width, drawing.signal)
      })
      .catch(() => {}) // one page that cannot be drawn stays blank
    return () => drawing.abort()
  }, [pdf, number, near, width])

  return (
    <li ref={place} data-page={number} aria-label={`Page ${number}`} className="mx-auto bg-white" style={{ width, height: width * shape }}>
      {near && <canvas ref={canvas} className="size-full" />}
    </li>
  )
}
