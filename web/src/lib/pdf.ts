// Draws the pages of a PDF. It only paints: nothing in the file runs, and none of its links work. It comes in a load of
// its own, because it is large and most conversations have no PDF.
import { getDocument, PDFWorker } from 'pdfjs-dist/legacy/build/pdf.mjs'
import PdfWorker from 'pdfjs-dist/legacy/build/pdf.worker.min.mjs?worker'

// What some PDFs need and do not carry: letters of other scripts, common fonts and formats of images.
const EXTRAS = import.meta.glob<string>(
  [
    '/node_modules/pdfjs-dist/cmaps/*.bcmap',
    '/node_modules/pdfjs-dist/standard_fonts/*.{pfb,ttf}',
    '/node_modules/pdfjs-dist/wasm/{jbig2,openjpeg,qcms_bg}.wasm',
  ],
  { query: '?url&no-inline', import: 'default', eager: true },
)
const FOLDERS: Record<string, string> = { cMapUrl: 'cmaps', standardFontDataUrl: 'standard_fonts', wasmUrl: 'wasm' }

class Extras {
  async fetch({ kind, filename }: { kind: string; filename: string }): Promise<Uint8Array> {
    const url = EXTRAS[`/node_modules/pdfjs-dist/${FOLDERS[kind]}/${filename}`]
    const res = url ? await fetch(url) : undefined
    if (!res?.ok) throw new Error(`${filename} is missing`)
    return new Uint8Array(await res.arrayBuffer())
  }
}

const MOST_PIXELS = 16_000_000 // an iPhone draws nothing in a larger canvas

export interface Pdf {
  pages: number
  /** Height over width of a page. */
  shape: (page: number) => Promise<number>
  /** Draws a page at a width, in pixels of the page. Aborting stops it. */
  draw: (page: number, canvas: HTMLCanvasElement, width: number, signal: AbortSignal) => Promise<void>
}

/** Opens a PDF, until it is aborted. */
export async function openPdf(url: string, signal: AbortSignal): Promise<Pdf> {
  const port = new PdfWorker()
  const task = getDocument({ url, worker: PDFWorker.create({ port }), BinaryDataFactory: Extras, useWorkerFetch: false })
  signal.addEventListener('abort', () => void task.destroy().finally(() => port.terminate()), { once: true })
  const doc = await task.promise
  return {
    pages: doc.numPages,
    shape: async (n) => {
      const { width, height } = (await doc.getPage(n)).getViewport({ scale: 1 })
      return height / width
    },
    draw: async (n, canvas, width, stop) => {
      const page = await doc.getPage(n)
      if (stop.aborted) return
      const whole = page.getViewport({ scale: 1 })
      const sharp = (width * Math.min(window.devicePixelRatio || 1, 3)) / whole.width
      const viewport = page.getViewport({ scale: Math.min(sharp, Math.sqrt(MOST_PIXELS / (whole.width * whole.height))) })
      canvas.width = Math.floor(viewport.width)
      canvas.height = Math.floor(viewport.height)
      const drawing = page.render({ canvas, viewport })
      stop.addEventListener('abort', () => drawing.cancel(), { once: true })
      await drawing.promise
    },
  }
}
