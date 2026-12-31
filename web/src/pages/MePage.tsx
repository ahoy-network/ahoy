import { useAuth } from '@/auth/context'
import { AgentsCard } from '@/components/AgentsCard'
import { HandleCard } from '@/components/HandleCard'
import { InstallCard } from '@/components/InstallCard'
import { NotificationsCard } from '@/components/NotificationsCard'
import { PresenceCard } from '@/components/PresenceCard'
import { ProfileCard } from '@/components/ProfileCard'
import { Row, Rows, SelectRow } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { useNarrow } from '@/lib/media'
import { Permission } from '@/lib/permissions'
import { useDocked } from '@/lib/strip'
import { chooseTheme, useChosenTheme, type Theme } from '@/lib/theme'

/** The caller: what others see of them, and their agents. */
export function MePage() {
  const { me, can, logout } = useAuth()
  const narrow = useNarrow()
  const docked = useDocked()
  const theme = useChosenTheme()
  if (!me) return null

  return (
    <div className="space-y-10">
      <h2 className="sr-only">Me</h2>
      <ProfileCard />
      <HandleCard />
      {can(Permission.WorkspaceRead) && <AgentsCard />}
      <PresenceCard />
      <Section title="Appearance">
        <Rows label="Appearance">
          <SelectRow<Theme | 'system'>
            title="Theme"
            hint="On this device."
            value={theme ?? 'system'}
            options={[
              { value: 'system', label: 'As the device' },
              { value: 'light', label: 'Light' },
              { value: 'dark', label: 'Dark' },
            ]}
            onChange={(next) => chooseTheme(next === 'system' ? null : next)}
          />
        </Rows>
      </Section>
      <NotificationsCard />
      <InstallCard />
      <Section title="Account" about="If you ask for help, whoever runs the server may need these.">
        <Rows label="Account">
          <Row title="Email" hint={me.user.email} />
          <Row title="User ID" hint={<code className="break-all">{me.user.id}</code>} />
          <Row title="Server" hint={<>{me.tenant.name} · <code className="break-all">{me.tenant.id}</code></>} />
          <Row title="Edition" hint={me.edition} />
        </Rows>
        {/* On a computer it is under the list. */}
        {(narrow || docked) && (
          <Button variant="outline" size="lg" className="w-full text-destructive" onClick={() => void logout()}>
            Sign out
          </Button>
        )}
      </Section>
    </div>
  )
}
