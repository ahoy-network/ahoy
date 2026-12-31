import { Download, File, FileArchive, FileSpreadsheet, FileText } from 'lucide-react'
import { useState } from 'react'

import { Viewer } from '@/components/Viewer'
import type { FileInfo } from '@/lib/api'
import { usePicturesAround } from '@/lib/around'
import { fileUrl, isPicture, opensHere, sizeText, thumbUrl } from '@/lib/files'
import { cn } from '@/lib/utils'

const WIDTH = 320
const HEIGHT = 240
const TILES = 4 // of a message with many pictures; the rest are seen from the last one

const ICONS = [
  { ends: /\.(zip|rar|7z|t?gz|tar|bz2|xz)$/i, icon: FileArchive },
  { ends: /\.(xlsx?|csv|tsv|ods|numbers)$/i, icon: FileSpreadsheet },
  { ends: /\.(pdf|docx?|odt|rtf|txt|md|pages)$/i, icon: FileText },
]

export function FileIcon({ name }: { name: string }) {
  const Icon = ICONS.find((i) => i.ends.test(name))?.icon ?? File
  return <Icon className="size-[18px] shrink-0 text-muted-foreground" aria-hidden />
}

/** The files of a message: pictures and PDFs open here, and the rest is only saved. */
export function Files({ files, url }: { files?: FileInfo[]; url?: (id: string) => string }) {
  const [seen, setSeen] = useState<{ files: FileInfo[]; start: number }>()
  const [broken, setBroken] = useState<string[]>([])
  const around = usePicturesAround()
  if (!files?.length) return null
  const address = url ?? fileUrl
  const small = url ?? thumbUrl
  const pictures = files.filter((f) => isPicture(f) && !broken.includes(f.id))
  const rest = files.filter((f) => !pictures.includes(f))
  const open = (f: FileInfo) => {
    // What waits for approval is in no conversation.
    const all = (!url && around?.()) || []
    const among = all.some((p) => p.id === f.id) ? all : pictures
    setSeen({ files: among, start: among.findIndex((p) => p.id === f.id) })
  }
  const fail = (f: FileInfo) => setBroken((ids) => [...ids, f.id])
  return (
    <>
      <ul aria-label="Files" className="my-1 flex max-w-full flex-col items-start gap-2">
        {pictures.length === 1 && (
          <li className="max-w-full">
            <Picture file={pictures[0]!} src={small(pictures[0]!.id)} onOpen={open} onError={fail} />
          </li>
        )}
        {pictures.length > 1 && (
          <li className="w-80 max-w-full">
            <ul aria-label={`${pictures.length} pictures`} className="grid grid-cols-2 gap-1 overflow-hidden rounded-lg">
              {pictures.slice(0, TILES).map((f, i) => (
                <li key={f.id} className={cn(pictures.length === 3 && i === 0 && 'col-span-2')}>
                  <Tile
                    file={f}
                    src={small(f.id)}
                    more={i === TILES - 1 ? pictures.length - TILES : 0}
                    className={cn('aspect-square', pictures.length === 3 && i === 0 && 'aspect-[2/1]')}
                    onOpen={open}
                    onError={fail}
                  />
                </li>
              ))}
            </ul>
          </li>
        )}
        {rest.map((f) => (
          <li key={f.id} className="max-w-full min-w-0">
            <Card file={f} href={address(f.id)} onOpen={opensHere(f) ? () => setSeen({ files: [f], start: 0 }) : undefined} />
          </li>
        ))}
      </ul>
      {seen && <Viewer {...seen} url={address} onClose={() => setSeen(undefined)} />}
    </>
  )
}

/** A document. One that opens here is still saved from its arrow. */
export function Card({ file, href, about, onOpen }: { file: FileInfo; href: string; about?: string; onOpen?: () => void }) {
  const what = (
    <>
      <FileIcon name={file.name} />
      <span className="min-w-0 flex-1 text-left">
        <span className="block truncate text-[13px] font-medium">{file.name}</span>
        <span className="block truncate text-xs text-faint">{[sizeText(file.size), about].filter(Boolean).join(' · ')}</span>
      </span>
    </>
  )
  const save = { href, download: file.name, 'aria-label': `Download ${file.name}, ${sizeText(file.size)}` }
  const arrow = <Download className="size-4 shrink-0 text-muted-foreground" aria-hidden />
  if (!onOpen) {
    return (
      <a {...save} className="flex w-72 max-w-full items-center gap-2.5 rounded-lg border bg-card px-3 py-2 hover:bg-hover">
        {what}
        {arrow}
      </a>
    )
  }
  return (
    <div className="flex w-72 max-w-full overflow-hidden rounded-lg border bg-card">
      <button
        type="button"
        aria-label={`Open ${file.name}`}
        className="flex min-w-0 flex-1 items-center gap-2.5 py-2 pl-3 hover:bg-hover focus-visible:-outline-offset-2"
        onClick={onOpen}
      >
        {what}
      </button>
      <a {...save} title="Download" className="grid w-10 shrink-0 place-items-center hover:bg-hover focus-visible:-outline-offset-2">
        {arrow}
      </a>
    </div>
  )
}

interface Drawn {
  file: FileInfo
  src: string
  onOpen: (file: FileInfo) => void
  onError: (file: FileInfo) => void
}

function Picture({ file, src, onOpen, onError }: Drawn) {
  const { width = 1, height = 1 } = file
  return (
    <button
      type="button"
      aria-label={`Open ${file.name}`}
      className="block max-w-full overflow-hidden rounded-lg border bg-sunk"
      // The space is there before the image, so what is read does not jump.
      style={{ width: Math.max(48, Math.round(width * Math.min(1, WIDTH / width, HEIGHT / height))) }}
      onClick={() => onOpen(file)}
    >
      <img
        src={src}
        alt={file.name}
        loading="lazy"
        className="w-full object-contain"
        style={{ aspectRatio: `${width} / ${height}`, maxHeight: HEIGHT }}
        onError={() => onError(file)}
      />
    </button>
  )
}

/** A picture among others, cut to its place. */
export function Tile({ file, src, more = 0, className, onOpen, onError }: Drawn & { more?: number; className?: string }) {
  return (
    <button
      type="button"
      aria-label={more ? `Open ${file.name} and ${more} more` : `Open ${file.name}`}
      className={cn('relative block w-full overflow-hidden bg-sunk focus-visible:-outline-offset-2', className)}
      onClick={() => onOpen(file)}
    >
      <img src={src} alt={file.name} loading="lazy" className="size-full object-cover" onError={() => onError(file)} />
      {more > 0 && (
        <span aria-hidden className="absolute inset-0 grid place-items-center bg-black/55 text-2xl font-medium text-white">
          +{more}
        </span>
      )}
    </button>
  )
}
