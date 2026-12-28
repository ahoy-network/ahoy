import { Download, File, FileArchive, FileSpreadsheet, FileText, X } from 'lucide-react'
import { useState } from 'react'

import { Button } from '@/components/ui/button'
import type { FileInfo } from '@/lib/api'
import { fileUrl, sizeText } from '@/lib/files'

const WIDTH = 320
const HEIGHT = 240

const ICONS = [
  { ends: /\.(zip|rar|7z|t?gz|tar|bz2|xz)$/i, icon: FileArchive },
  { ends: /\.(xlsx?|csv|tsv|ods|numbers)$/i, icon: FileSpreadsheet },
  { ends: /\.(pdf|docx?|odt|rtf|txt|md|pages)$/i, icon: FileText },
]

export function FileIcon({ name }: { name: string }) {
  const Icon = ICONS.find((i) => i.ends.test(name))?.icon ?? File
  return <Icon className="size-[18px] shrink-0 text-muted-foreground" aria-hidden />
}

/** The files of a message: images in sight, and the rest to save. Nothing is opened. */
export function Files({ files, url = fileUrl }: { files?: FileInfo[]; url?: (id: string) => string }) {
  if (!files?.length) return null
  return (
    <ul aria-label="Files" className="my-1 flex flex-wrap gap-2">
      {files.map((f) => (
        <li key={f.id} className="max-w-full min-w-0">
          {f.width && f.height ? <Picture file={f} src={url(f.id)} /> : <Card file={f} href={url(f.id)} />}
        </li>
      ))}
    </ul>
  )
}

function Card({ file, href }: { file: FileInfo; href: string }) {
  return (
    <a
      href={href}
      download={file.name}
      aria-label={`Download ${file.name}, ${sizeText(file.size)}`}
      className="flex w-72 max-w-full items-center gap-2.5 rounded-lg border bg-card px-3 py-2 hover:bg-hover"
    >
      <FileIcon name={file.name} />
      <span className="min-w-0 flex-1">
        <span className="block truncate text-[13px] font-medium">{file.name}</span>
        <span className="block text-xs text-faint">{sizeText(file.size)}</span>
      </span>
      <Download className="size-4 shrink-0 text-muted-foreground" aria-hidden />
    </a>
  )
}

function Picture({ file, src }: { file: FileInfo; src: string }) {
  const [open, setOpen] = useState(false)
  const [broken, setBroken] = useState(false)
  const { width = 1, height = 1 } = file
  if (broken) return <Card file={file} href={src} />
  return (
    <>
      <button
        type="button"
        aria-label={`Open ${file.name}`}
        className="block max-w-full overflow-hidden rounded-lg border bg-sunk"
        // The space is there before the image, so what is read does not jump.
        style={{ width: Math.max(48, Math.round(width * Math.min(1, WIDTH / width, HEIGHT / height))) }}
        onClick={() => setOpen(true)}
      >
        <img
          src={src}
          alt={file.name}
          loading="lazy"
          className="w-full object-contain"
          style={{ aspectRatio: `${width} / ${height}`, maxHeight: HEIGHT }}
          onError={() => setBroken(true)}
        />
      </button>
      {open && (
        <dialog
          ref={(el) => {
            if (el && !el.open) el.showModal()
          }}
          aria-label={file.name}
          className="m-auto max-h-[92dvh] max-w-[92vw] flex-col overflow-hidden rounded-lg bg-card text-foreground shadow-overlay backdrop:bg-black/60 open:flex"
          onClose={() => setOpen(false)}
          onClick={(e) => {
            if (e.target === e.currentTarget) setOpen(false)
          }}
        >
          <p className="flex items-center gap-2 border-b py-2 pr-2 pl-4 text-[13px]">
            <span className="min-w-0 truncate font-medium">{file.name}</span>
            <span className="shrink-0 text-xs text-faint">{sizeText(file.size)}</span>
            <Button asChild variant="ghost" size="sm" className="ml-auto">
              <a href={src} download={file.name}>
                <Download aria-hidden /> Download
              </a>
            </Button>
            <Button variant="ghost" size="icon" aria-label="Close" onClick={() => setOpen(false)}>
              <X aria-hidden />
            </Button>
          </p>
          <img src={src} alt={file.name} className="min-h-0 max-w-full flex-1 object-contain" />
        </dialog>
      )}
    </>
  )
}
