// Shows the notices of Ahoy. It keeps nothing of the web, so a deploy never
// leaves anyone with an old one. Safari shows them by itself, from the same
// message, and does not run this.

self.addEventListener('install', () => self.skipWaiting())
self.addEventListener('activate', (event) => event.waitUntil(self.clients.claim()))

self.addEventListener('push', (event) => {
  const { title, body, tag, navigate, app_badge } = event.data.json().notification
  event.waitUntil(
    Promise.all([
      self.registration.showNotification(title, { body, tag, renotify: true, icon: '/icon-192.png', data: navigate }),
      // The number on the icon, when the server knows it and the browser has one.
      app_badge !== undefined && self.navigator.setAppBadge?.(Number(app_badge))?.catch(() => {}),
    ]),
  )
})

self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  event.waitUntil(open(event.notification.data))
})

// A page of a server that is open goes there by itself, without losing what was
// being written in it. Any other, such as the sign-in, would not listen.
async function open(url) {
  const pages = await self.clients.matchAll({ type: 'window', includeUncontrolled: true })
  const of = (address) => new URL(address).pathname.match(/^\/s\/[^/]+/)?.[0]
  const page = pages.find((p) => of(p.url) === of(url)) ?? pages.find((p) => of(p.url))
  if (!page) return self.clients.openWindow(url)
  await page.focus()
  page.postMessage({ open: url })
}
