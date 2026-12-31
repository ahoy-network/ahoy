import { act, render, screen } from '@testing-library/react'

import { later } from '@/lib/later'

it('asks again for a part that did not come, and once for one that did', async () => {
  const load = vi.fn().mockRejectedValueOnce(new Error('no network')).mockResolvedValue('here')
  const part = later<string>(load)
  function Page() {
    const { value, failed } = part.useIt()
    return <p>{value ?? (failed ? 'failed' : 'waiting')}</p>
  }
  render(<Page />)
  expect(screen.getByText('waiting')).toBeInTheDocument()
  expect(await screen.findByText('failed')).toBeInTheDocument()
  await act(() => part.ask())
  expect(screen.getByText('here')).toBeInTheDocument()
  await part.ask()
  expect(load).toHaveBeenCalledTimes(2)
})
