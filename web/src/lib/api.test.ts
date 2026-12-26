import { ApiError, fetchMe, loginUrl, logout, safeNext } from '@/lib/api'
import { json, makeMe, mockFetch, unauthorized } from '@/test/utils'

describe('fetchMe', () => {
  it('returns the user and sends cookies', async () => {
    const me = makeMe()
    const { fetch } = mockFetch({ 'GET /api/v1/me': json(me) })
    await expect(fetchMe()).resolves.toEqual(me)
    expect(fetch.mock.calls[0]?.[1]).toMatchObject({ credentials: 'same-origin' })
  })

  it('maps 401 to null (signed out), not an error', async () => {
    mockFetch({ 'GET /api/v1/me': unauthorized })
    await expect(fetchMe()).resolves.toBeNull()
  })

  it('throws an ApiError carrying code and request id for other failures', async () => {
    mockFetch({
      'GET /api/v1/me': json({ error: { code: 'INTERNAL', message: 'boom', request_id: 'req-9' } }, 500),
    })
    await expect(fetchMe()).rejects.toMatchObject({ name: 'ApiError', status: 500, code: 'INTERNAL', requestId: 'req-9' })
  })

  it('survives a non-JSON error body such as a proxy page', async () => {
    mockFetch({ 'GET /api/v1/me': new Response('<html>bad gateway</html>', { status: 502, statusText: 'Bad Gateway' }) })
    const err = await fetchMe().catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 502, code: 'UNKNOWN', message: 'Bad Gateway' })
  })
})

describe('logout', () => {
  it('POSTs and returns the redirect', async () => {
    const { calls } = mockFetch({ 'POST /auth/logout': json({ redirect: 'https://idp.test/logout' }) })
    await expect(logout()).resolves.toBe('https://idp.test/logout')
    expect(calls).toEqual(['POST /auth/logout'])
  })
})

describe('loginUrl', () => {
  it('keeps same-site paths', () => {
    expect(loginUrl('/rooms?x=1')).toBe('/auth/login?next=%2Frooms%3Fx%3D1')
  })
  it.each(['https://evil.test', '//evil.test', 'evil', ''])('refuses %j', (next) => {
    expect(loginUrl(next)).toBe('/auth/login?next=%2F')
  })
  it('defaults to /', () => {
    expect(loginUrl()).toBe('/auth/login?next=%2F')
  })
})

describe('safeNext', () => {
  it.each([
    ['/rooms', '/rooms'],
    ['/a?b=1#c', '/a?b=1#c'],
    ['//evil.test', '/'],
    ['/\\evil.test', '/'],
    ['https://evil.test', '/'],
    [null, '/'],
    [undefined, '/'],
  ])('%j -> %j', (input, want) => {
    expect(safeNext(input)).toBe(want)
  })
})
