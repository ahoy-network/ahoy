import { useAuth } from '@/auth/context'
import { MessageButton } from '@/components/MessageButton'
import { PagedList } from '@/components/PagedList'
import { Badge } from '@/components/ui/badge'
import { fetchPeople } from '@/lib/api'
import { usePaged } from '@/lib/paged'

const day = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' })

export function PeoplePage() {
  const { me } = useAuth()
  const people = usePaged(['people', 'list'], fetchPeople)

  return (
    <div className="max-w-3xl space-y-6">
      <div className="space-y-2">
        <h1 className="text-2xl font-semibold">People</h1>
        <p className="text-muted-foreground">Everyone in {me?.tenant.name} who has signed in to Ahoy.</p>
      </div>
      <PagedList query={people} label="People" empty="Nobody has signed in yet.">
        {(p) => (
          <>
            <div className="min-w-0">
              <p className="truncate font-medium">
                {p.name || p.handle} <span className="font-normal text-muted-foreground">@{p.handle}</span>{' '}
                {p.id === me?.user.id && <Badge variant="secondary">You</Badge>}
              </p>
              <p className="truncate text-sm text-muted-foreground">{p.email}</p>
            </div>
            <div className="flex shrink-0 items-center gap-3">
              <p className="text-sm text-muted-foreground">
                Last sign-in <time dateTime={p.last_seen_at}>{day.format(new Date(p.last_seen_at))}</time>
              </p>
              {p.id !== me?.user.id && <MessageButton to={{ user_id: p.id }} name={p.name || p.handle} />}
            </div>
          </>
        )}
      </PagedList>
    </div>
  )
}
