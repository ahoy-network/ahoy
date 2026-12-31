// The server (a team, in the API) of this page. Each has its own address,
// /s/<slug>, and changing server loads another page: nothing of one stays in
// the memory of another.

import { isNarrow } from '@/lib/media'

const KEY = 'ahoy.server'

/** The one in the address, or '' outside of any. */
export function currentServer(): string {
  return /^\/s\/([a-z0-9-]+)(?=\/|$)/.exec(window.location.pathname)?.[1] ?? ''
}

/** Where a path of the web is in a server; without one, the path itself. */
export function serverPath(path: string, slug = currentServer()): string {
  return slug ? `/s/${slug}${path === '/' ? '' : path}` : path
}

/** Where a path of the API is for the server of this page. */
export function apiPath(path: string): string {
  const slug = currentServer()
  return slug ? path.replace(/^\/api\/v1\//, `/api/v1/s/${slug}/`) : path
}

/** Loads the first page of a server, or of the way to one. On a phone nothing is under it, as under any section. */
export function visit(slug = ''): void {
  const path = serverPath('/', slug)
  if (isNarrow()) window.location.replace(path)
  else load(path)
}

/** Loads an address of the site that is of no server in particular. */
export function load(path: string): void {
  window.location.assign(path)
}

/** The one this browser was in last. */
export const lastServer = () => localStorage.getItem(KEY)

export const rememberServer = (slug: string) => localStorage.setItem(KEY, slug)
