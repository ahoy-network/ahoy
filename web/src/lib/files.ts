import { useQuery } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import { ApiError, cancelUpload, fetchFilePolicy, sendPart, startUpload, type AgentFiles, type FileInfo } from '@/lib/api'
import { Permission } from '@/lib/permissions'
import { apiPath } from '@/lib/server'

export const MAX_FILES = 10 // in a message, as the server counts them
const TRIES = 4

export const fileKeys = { policy: ['files', 'policy'] as const, space: ['files', 'space'] as const }

/** What the server lets people and agents send. */
export function useFilePolicy() {
  const { can } = useAuth()
  return useQuery({ queryKey: fileKeys.policy, queryFn: fetchFilePolicy, enabled: can(Permission.RoomRead) })
}

/** From the loosest to the strictest. */
export const AGENT_FILES: AgentFiles[] = ['free', 'ask', 'none']

export const stricter = (a: AgentFiles, b: AgentFiles) => (AGENT_FILES.indexOf(a) > AGENT_FILES.indexOf(b) ? a : b)

/** Where a file of a message is; the browser saves it, or draws it when it is an image. */
export const fileUrl = (id: string) => apiPath(`/api/v1/files/${encodeURIComponent(id)}/content`)

/** Where the small copy of a picture is. */
export const thumbUrl = (id: string) => apiPath(`/api/v1/files/${encodeURIComponent(id)}/thumbnail`)

/** Where a file that waits for the caller's approval is. */
export const draftFileUrl = (draft: string, id: string) =>
  apiPath(`/api/v1/drafts/${encodeURIComponent(draft)}/files/${encodeURIComponent(id)}`)

/** The server measured it, so the browser may draw it. */
export const isPicture = (f: FileInfo) => !!f.width && !!f.height

const LARGEST_PDF = 50 * 2 ** 20 // a phone has no memory for more

/** A document that is read without leaving Ahoy. */
export const opensHere = (f: FileInfo) => /\.pdf$/i.test(f.name) && f.size <= LARGEST_PDF

const UNITS = ['B', 'KB', 'MB', 'GB', 'TB']

export function sizeText(bytes: number): string {
  let unit = 0
  for (; bytes >= 1024 && unit < UNITS.length - 1; unit++) bytes /= 1024
  return `${bytes.toLocaleString(undefined, { maximumFractionDigits: bytes < 10 && unit > 0 ? 1 : 0 })} ${UNITS[unit]}`
}

/** A file chosen for a message that is not sent yet. */
export interface Attachment {
  key: number
  file: File
  /** Of the upload, once the server knows of it. */
  id?: string
  sent: number
  ready: boolean
  error: Error | null
}

/** The files of a message being written. They go up one after another, while it is written. */
export class Attachments {
  private items: Attachment[] = []
  private readonly listeners = new Set<() => void>()
  private last = 0
  private queue: Promise<void> = Promise.resolve()

  readonly subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => void this.listeners.delete(listener)
  }

  readonly snapshot = () => this.items

  add(files: File[]) {
    const added = files.map((file) => ({ key: ++this.last, file, sent: 0, ready: false, error: null }))
    this.set([...this.items, ...added])
    for (const { key } of added) this.enqueue(key)
  }

  /** Goes on from the last part that arrived. */
  retry(key: number) {
    if (!this.find(key)?.error) return
    this.change(key, { error: null })
    this.enqueue(key)
  }

  remove(key: number) {
    const id = this.find(key)?.id
    this.set(this.items.filter((a) => a.key !== key))
    if (id) forget(id)
  }

  /** What goes in the message, which starts over without any. */
  take(): FileInfo[] {
    const taken = this.items.flatMap(({ id, file }) => (id ? [{ id, name: file.name, size: file.size }] : []))
    this.set([])
    return taken
  }

  private enqueue(key: number) {
    this.queue = this.queue.then(() => this.upload(key))
  }

  private async upload(key: number) {
    for (let failures = 0; ; ) {
      const now = this.find(key)
      if (!now || now.ready) return
      try {
        const { file, id, sent } = now
        const up = id
          ? await sendPart(id, sent, file.slice(sent, sent + this.part, 'application/octet-stream'))
          : await startUpload(file.name || 'file', file.size)
        this.part = up.part_bytes
        if (this.find(key)) this.change(key, { id: up.id, sent: up.received, ready: up.ready })
        else forget(up.id)
        failures = 0
      } catch (err) {
        const refused = err instanceof ApiError && err.status < 500
        // The server no longer has it: trying again starts from the beginning.
        const lost = refused && err.status === 404 ? { id: undefined, sent: 0 } : {}
        if (refused || ++failures === TRIES) return this.change(key, { ...lost, error: err as Error })
        await new Promise((done) => setTimeout(done, 300 * 2 ** failures))
      }
    }
  }

  private part = 0

  private find(key: number) {
    return this.items.find((a) => a.key === key)
  }

  private change(key: number, patch: Partial<Attachment>) {
    this.set(this.items.map((a) => (a.key === key ? { ...a, ...patch } : a)))
  }

  private set(items: Attachment[]) {
    this.items = items
    for (const listener of this.listeners) listener()
  }
}

/** Takes away an upload that no message has. One left behind expires. */
export function forget(id: string) {
  cancelUpload(id).catch(() => {})
}
