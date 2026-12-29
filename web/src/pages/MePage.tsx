import { useAuth } from '@/auth/context'
import { AgentsCard } from '@/components/AgentsCard'
import { ConnectedAppsCard } from '@/components/ConnectedAppsCard'
import { HandleCard } from '@/components/HandleCard'
import { MachinesCard } from '@/components/MachinesCard'
import { ProfileCard } from '@/components/ProfileCard'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Permission } from '@/lib/permissions'

function Row({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="grid grid-cols-[8rem_1fr] gap-2 py-1.5 text-sm">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="break-all">{children}</dd>
    </div>
  )
}

export function MePage() {
  const { me, can } = useAuth()
  if (!me) return null

  return (
    <div className="space-y-6">
      <h2 className="text-base font-semibold">Me</h2>
      <ProfileCard />
      <HandleCard />
      <Card>
        <CardHeader>
          <CardTitle>Account</CardTitle>
        </CardHeader>
        <CardContent>
          <dl>
            <Row label="Email">{me.user.email}</Row>
            <Row label="User ID">
              <code>{me.user.id}</code>
            </Row>
          </dl>
        </CardContent>
      </Card>
      {can(Permission.WorkspaceRead) && <AgentsCard />}
      <ConnectedAppsCard />
      <MachinesCard />
      <Card>
        <CardHeader>
          <CardTitle>Server</CardTitle>
        </CardHeader>
        <CardContent>
          <dl>
            <Row label="Name">{me.tenant.name}</Row>
            <Row label="Server ID">
              <code>{me.tenant.id}</code>
            </Row>
            <Row label="Edition">{me.edition}</Row>
          </dl>
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>Permissions</CardTitle>
        </CardHeader>
        <CardContent>
          {me.permissions.length === 0 ? (
            <p className="text-sm text-muted-foreground">You have no permissions in this server.</p>
          ) : (
            <ul aria-label="Permissions" className="flex flex-wrap gap-2">
              {me.permissions.map((p) => (
                <li key={p}>
                  <Badge variant="secondary">{p}</Badge>
                </li>
              ))}
            </ul>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
