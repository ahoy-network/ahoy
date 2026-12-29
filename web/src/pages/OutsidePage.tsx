import { useMutation, useQuery } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import { FormError } from '@/components/Field'
import { JoinWithLink, Received } from '@/components/JoinServer'
import { Button } from '@/components/ui/button'
import { WelcomePage } from '@/components/WelcomePage'
import { accountKey, fetchAccount } from '@/lib/api'
import { currentServer, serverPath } from '@/lib/server'

/** For someone signed in who opens a server they are not in, which may not exist. */
export function OutsidePage() {
  const { logout } = useAuth()
  const account = useQuery({ queryKey: accountKey, queryFn: fetchAccount })
  const signOut = useMutation({ mutationFn: logout })
  const others = account.data?.teams.filter((t) => t.slug !== currentServer()) ?? []

  return (
    <WelcomePage
      title="You are not in this server"
      text="It may have another address, or you may need an invitation to enter."
    >
      {others.map((t) => (
        <Button key={t.id} asChild className="w-full" size="lg">
          <a href={serverPath('/', t.slug)}>Go to {t.name}</a>
        </Button>
      ))}
      {account.data && (
        <>
          <Received />
          <JoinWithLink />
        </>
      )}
      {account.data && (
        <p className="text-sm text-muted-foreground">
          You are signed in as {account.data.user.email || account.data.user.name}.
        </p>
      )}
      <Button variant="outline" className="w-full" disabled={signOut.isPending} onClick={() => signOut.mutate()}>
        Sign out
      </Button>
      <FormError error={account.error ?? signOut.error} />
    </WelcomePage>
  )
}
