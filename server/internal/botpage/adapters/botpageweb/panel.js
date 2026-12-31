// The script of Ahoy for the panels of connectors. It gives them:
//
//   Ahoy.viewer()           who looks: { id, name, role, guest, channel: { id, name } }
//   Ahoy.fetch(path, init)  as fetch, to the panel's own server, which gets who looks in the header Ahoy-Viewer
//
// It also follows the light or dark look of Ahoy, with color-scheme and data-theme on <html>.
(() => {
  const HOME = "{home}"
  const EARLY = 30_000 // milliseconds before its end that a token is asked for again
  const PATIENCE = 10_000 // milliseconds that Ahoy has to answer
  let last // { token, viewer, until }
  let asking // the answer on its way: { promise, resolve, reject }

  function ask() {
    if (asking) return asking.promise
    if (window.parent === window) return Promise.reject(new Error('This panel opens from Ahoy'))
    const mine = (asking = defer())
    const { promise } = mine
    setTimeout(() => {
      if (asking !== mine) return
      asking = undefined
      mine.reject(new Error('Ahoy does not answer'))
    }, PATIENCE)
    window.parent.postMessage({ type: 'ahoy:who' }, HOME)
    return promise
  }

  function defer() {
    const d = {}
    d.promise = new Promise((resolve, reject) => Object.assign(d, { resolve, reject }))
    return d
  }

  const now = async () => (last && Date.now() < last.until - EARLY ? last : ask())

  window.addEventListener('message', (e) => {
    if (e.source !== window.parent || e.origin !== HOME || !e.data) return
    if (e.data.type === 'ahoy:theme') {
      document.documentElement.dataset.theme = e.data.theme
      document.documentElement.style.colorScheme = e.data.theme
    }
    if (e.data.type !== 'ahoy:viewer' || !asking) return
    const { resolve, reject } = asking
    asking = undefined
    if (!e.data.token) return reject(new Error('You cannot see this panel now'))
    last = { token: e.data.token, viewer: e.data.viewer, until: Date.now() + e.data.expires_in * 1000 }
    resolve(last)
  })

  async function send(path, init, again) {
    const url = new URL(path, location.href)
    // The token says who looks to this panel's server, and to nobody else.
    if (url.origin !== location.origin) throw new Error('Ahoy.fetch only asks the server of the panel')
    const { token } = await now()
    const headers = new Headers(init && init.headers)
    headers.set('Ahoy-Panel', token)
    const answer = await fetch(url, { ...init, headers, redirect: 'error' })
    if (!again || !answer.headers.has('Ahoy-Panel')) return answer
    last = undefined // Ahoy refused it before the connector heard of it
    return send(path, init, false)
  }

  window.Ahoy = Object.freeze({
    viewer: async () => (await now()).viewer,
    fetch: (path, init) => send(path, init, true),
  })
  if (window.parent !== window) window.parent.postMessage({ type: 'ahoy:ready' }, HOME)
})()
