import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { changeHandle, type Person } from '@/lib/api'
import { isMissing, myPersonKey, useMyPerson } from '@/lib/people'

/** Shows and changes the caller's handle. */
export function HandleCard() {
  const person = useMyPerson()

  return (
    <Card>
      <CardHeader>
        <CardTitle>Handle</CardTitle>
        <CardDescription>How others mention you.</CardDescription>
      </CardHeader>
      <CardContent>
        {person.isPending && <p className="text-sm text-muted-foreground">Loading…</p>}
        {person.isError && (
          <p role="alert" className="text-sm">
            {isMissing(person.error)
              ? 'You don’t have a handle yet. Sign out and in again to get one.'
              : person.error.message}
          </p>
        )}
        {person.data && <HandleForm person={person.data} />}
      </CardContent>
    </Card>
  )
}

function HandleForm({ person }: { person: Person }) {
  const client = useQueryClient()
  const [handle, setHandle] = useState(person.handle)
  const save = useMutation({
    mutationFn: changeHandle,
    onSuccess: async (updated) => {
      client.setQueryData(myPersonKey, updated)
      setHandle(updated.handle)
      await client.invalidateQueries({ queryKey: ['people', 'list'] })
    },
  })

  return (
    <form
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate(handle)
      }}
    >
      <div className="flex items-center gap-2">
        <span className="text-muted-foreground" aria-hidden>
          @
        </span>
        <Input
          aria-label="Handle"
          aria-invalid={save.isError}
          aria-describedby="handle-status"
          autoCapitalize="none"
          autoComplete="off"
          spellCheck={false}
          value={handle}
          onChange={(e) => {
            setHandle(e.target.value)
            save.reset()
          }}
        />
        <Button type="submit" disabled={save.isPending || handle === person.handle}>
          Save
        </Button>
      </div>
      <p id="handle-status" role={save.isError ? 'alert' : 'status'} className="text-sm text-muted-foreground">
        {save.isError ? save.error.message : save.isSuccess ? 'Saved.' : ''}
      </p>
    </form>
  )
}
