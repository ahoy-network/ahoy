import { useInfiniteQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'

import { Card, Tile } from '@/components/Files'
import { Button } from '@/components/ui/button'
import { Viewer } from '@/components/Viewer'
import { fetchMessages, type FileInfo } from '@/lib/api'
import { fileUrl, isPicture, opensHere, thumbUrl } from '@/lib/files'
import { nameOf } from '@/lib/rooms'
import { cn } from '@/lib/utils'

const day = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' })

/** Everything that was sent in a conversation, from the newest. `count` is how many files are known: another means a change. */
export function SharedFiles({ room, count }: { room: string; count: number }) {
  const [show, setShow] = useState<'photos' | 'files'>('photos')
  const [seen, setSeen] = useState<{ files: FileInfo[]; start: number }>()
  const [broken, setBroken] = useState<string[]>([])
  const pages = useInfiniteQuery({
    queryKey: ['rooms', room, 'files'],
    queryFn: ({ pageParam }) => fetchMessages(room, { files: true, before: pageParam }),
    initialPageParam: 0,
    getNextPageParam: (last) => (last.page.more ? last.items[0]?.seq : undefined),
  })
  const { refetch } = pages
  useEffect(() => void refetch(), [refetch, count])

  const sent = (pages.data?.pages ?? []).flatMap((p) => [...p.items].reverse().flatMap((m) => (m.files ?? []).map((file) => ({ file, m }))))
  const photos = sent.flatMap(({ file }) => (isPicture(file) && !broken.includes(file.id) ? [file] : []))
  const files = sent.filter(({ file }) => !photos.includes(file))
  const some = show === 'photos' ? photos.length > 0 : files.length > 0

  return (
    <section aria-label="Photos and files" className="px-5 py-4">
      <h4 className="mb-1.5 text-[13px] text-faint">Photos and files</h4>
      <div role="group" aria-label="Show" className="mb-2.5 flex gap-1">
        {(['photos', 'files'] as const).map((s) => (
          <button
            key={s}
            type="button"
            aria-pressed={show === s}
            className={cn(
              'h-8 rounded-md px-2.5 text-[13px] font-medium text-muted-foreground hover:bg-hover finger:h-10',
              show === s && 'bg-selected text-foreground hover:bg-selected',
            )}
            onClick={() => setShow(s)}
          >
            {s === 'photos' ? 'Photos' : 'Files'}
          </button>
        ))}
      </div>
      {pages.isError && !pages.data && <p className="text-sm text-muted-foreground">{pages.error.message}</p>}
      {pages.data && !some && (
        <p className="text-sm text-muted-foreground">
          {pages.hasNextPage ? 'None in the last messages.' : show === 'photos' ? 'No photos yet.' : 'No files yet.'}
        </p>
      )}
      {show === 'photos' && photos.length > 0 && (
        <ul aria-label="Photos" className="grid grid-cols-3 gap-1 overflow-hidden rounded-lg">
          {photos.map((f) => (
            <li key={f.id}>
              <Tile
                file={f}
                src={thumbUrl(f.id)}
                className="aspect-square"
                onOpen={() => {
                  // As in the conversation: the next one is newer.
                  const all = [...photos].reverse()
                  setSeen({ files: all, start: all.indexOf(f) })
                }}
                onError={() => setBroken((ids) => [...ids, f.id])}
              />
            </li>
          ))}
        </ul>
      )}
      {show === 'files' && files.length > 0 && (
        <ul aria-label="Files" className="space-y-1.5 [&_a]:w-full [&_div]:w-full [&_div>a]:w-10">
          {files.map(({ file, m }) => (
            <li key={file.id}>
              <Card
                file={file}
                href={fileUrl(file.id)}
                about={`${nameOf(m.author)}, ${day.format(new Date(m.created_at))}`}
                onOpen={opensHere(file) ? () => setSeen({ files: [file], start: 0 }) : undefined}
              />
            </li>
          ))}
        </ul>
      )}
      {pages.hasNextPage && (
        <Button variant="outline" size="sm" className="mt-3 w-full" disabled={pages.isFetchingNextPage} onClick={() => void pages.fetchNextPage()}>
          Show older ones
        </Button>
      )}
      {seen && <Viewer {...seen} url={fileUrl} onClose={() => setSeen(undefined)} />}
    </section>
  )
}
