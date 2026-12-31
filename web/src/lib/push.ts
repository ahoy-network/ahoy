import { useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { useNavigate } from 'react-router-dom'

import { addPushDevice, ApiError, fetchPush, removePushDevice, renewPushDevice, type PushRegistration } from '@/lib/api'
import { currentServer, load, serverPath } from '@/lib/server'

export const pushKey = ['push'] as const

// The id that this browser has as a device. Ahoy may have forgotten it.
const KEY = 'ahoy.push'

export const deviceHere = () => localStorage.getItem(KEY)

/** Whether this browser can show notices. On an iPhone, only Ahoy installed can. */
export const canPush = () => 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window

/** How to call this browser in the list of devices. */
export function nameHere({ userAgent, maxTouchPoints } = navigator): string {
  if (/iPhone|iPod/.test(userAgent)) return 'iPhone'
  if (/iPad/.test(userAgent) || (/Macintosh/.test(userAgent) && maxTouchPoints > 1)) return 'iPad'
  const browser = [
    ['Edge', /Edg/],
    ['Firefox', /Firefox/],
    ['Chrome', /Chrome/],
    ['Safari', /Safari/],
  ].find(([, mark]) => (mark as RegExp).test(userAgent))?.[0]
  const system = [
    ['Android', /Android/],
    ['Mac', /Macintosh/],
    ['Windows', /Windows/],
    ['Linux', /Linux/],
  ].find(([, mark]) => (mark as RegExp).test(userAgent))?.[0]
  return `${browser ?? 'Browser'}${system ? ` on ${system}` : ''}`
}

const encode = (raw: ArrayBuffer) =>
  btoa(String.fromCharCode(...new Uint8Array(raw)))
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/, '')

/** The address of this browser for the server with that key, made again when it was for another key. */
async function subscribe(publicKey: string): Promise<PushRegistration> {
  await navigator.serviceWorker.register('/sw.js')
  const { pushManager } = await navigator.serviceWorker.ready
  let now = await pushManager.getSubscription()
  const key = now?.options.applicationServerKey
  if (now && key && encode(key) !== publicKey) {
    await now.unsubscribe()
    now = null
  }
  now ??= await pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: publicKey })
  const { endpoint, keys } = now.toJSON()
  return { name: nameHere(), endpoint: endpoint ?? '', p256dh: keys?.p256dh ?? '', auth: keys?.auth ?? '' }
}

async function forget(): Promise<void> {
  localStorage.removeItem(KEY)
  const registration = await navigator.serviceWorker.getRegistration()
  await (await registration?.pushManager.getSubscription())?.unsubscribe()
}

/** Turns notices on here. A phone only asks when it comes from a tap, so call it from one. */
export async function turnOn(publicKey: string): Promise<void> {
  if ((await Notification.requestPermission()) !== 'granted') return
  const device = await addPushDevice(await subscribe(publicKey))
  localStorage.setItem(KEY, device.id)
}

export async function turnOff(id: string): Promise<void> {
  try {
    await removePushDevice(id)
  } catch (error) {
    if (!isGone(error)) throw error
  }
  if (id === deviceHere()) await forget()
}

/** The number on the icon of the installed app. Where there is none, nothing happens. */
export function setBadge(count: number): void {
  // Some browsers refuse it until notices are allowed.
  navigator.setAppBadge?.(count).catch(() => {})
}

/** Takes away the notices of a conversation, or of one of its threads, that was read here. */
export async function clearNotices(room: string, thread?: string): Promise<void> {
  if (!deviceHere() || !canPush()) return
  const registration = await navigator.serviceWorker.getRegistration()
  for (const n of (await registration?.getNotifications()) ?? []) if (n.tag.endsWith(thread ? `:${room}:${thread}` : `:${room}`)) n.close()
}

const isGone = (error: unknown) => error instanceof ApiError && error.status === 404

/** Tells the server that Ahoy was opened here, with the address the browser has now. */
async function renew(id: string): Promise<void> {
  if (Notification.permission !== 'granted') return turnOff(id)
  try {
    await renewPushDevice(id, await subscribe((await fetchPush()).public_key))
  } catch (error) {
    // Turned off from another device, or by signing out.
    if (isGone(error)) await forget()
  }
}

/** Keeps the notices of this browser alive, and opens what one touches in the page that is already open. */
export function usePushHere(): void {
  const navigate = useNavigate()
  const client = useQueryClient()

  useEffect(() => {
    const id = deviceHere()
    if (id && canPush()) renew(id).then(() => client.invalidateQueries({ queryKey: pushKey }), () => {})
  }, [client])

  useEffect(() => {
    const worker = navigator.serviceWorker as ServiceWorkerContainer | undefined
    if (!worker) return
    const onMessage = ({ data }: MessageEvent<{ open?: string }>) => {
      if (!data.open) return
      const { origin, pathname, search } = new URL(data.open)
      if (origin !== window.location.origin) return
      const base = serverPath('/')
      if (currentServer() && pathname.startsWith(`${base}/`)) void navigate(pathname.slice(base.length) + search)
      else load(pathname + search)
    }
    worker.addEventListener('message', onMessage)
    return () => worker.removeEventListener('message', onMessage)
  }, [navigate])
}
