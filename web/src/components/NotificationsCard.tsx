import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'

import { FormError } from '@/components/Field'
import { Row, Rows, SwitchRow } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Menu } from '@/components/ui/menu'
import { ago } from '@/lib/agents'
import { fetchPush, setPushPreferences, testPushDevice, type Push, type PushPreferences } from '@/lib/api'
import { useWayToInstall } from '@/lib/install'
import { canPush, deviceHere, pushKey, turnOff, turnOn } from '@/lib/push'

const KINDS: { key: keyof PushPreferences; title: string; hint: string }[] = [
  { key: 'direct', title: 'Direct messages', hint: 'When someone writes to you.' },
  { key: 'mentions', title: 'Mentions and replies', hint: 'When someone names you in a channel or answers you in a thread.' },
  { key: 'waiting', title: 'What waits for you', hint: 'Drafts to send, messages to approve and changes to decide.' },
]

/** Where and of what the person is told while they are not looking at Ahoy. */
export function NotificationsCard() {
  const client = useQueryClient()
  const refresh = () => client.invalidateQueries({ queryKey: pushKey })
  const push = useQuery({ queryKey: pushKey, queryFn: fetchPush })
  const on = useMutation({ mutationFn: turnOn, onSettled: refresh })
  const off = useMutation({ mutationFn: turnOff, onSettled: refresh })
  const test = useMutation({ mutationFn: testPushDevice, onError: refresh })
  const choose = useMutation({
    mutationFn: setPushPreferences,
    onMutate: (preferences) => client.setQueryData<Push>(pushKey, (old) => old && { ...old, preferences }),
    onSettled: refresh,
  })
  if (!push.data) return push.error ? <FormError error={push.error} /> : null

  const { devices, preferences, public_key } = push.data
  const here = devices.find((d) => d.id === deviceHere())
  return (
    <Section
      title="Notifications"
      about="They say who wrote and where, never what the message says. If you read it within a few seconds, you get none."
    >
      <Rows label="Notifications">
        <ThisDevice
          on={!!here}
          pending={on.isPending || off.isPending}
          onChange={(wanted) => (wanted ? on.mutate(public_key) : here && off.mutate(here.id))}
        />
        {devices.length > 0 &&
          KINDS.map(({ key, title, hint }) => (
            <SwitchRow
              key={key}
              title={title}
              hint={hint}
              checked={preferences[key]}
              disabled={choose.isPending}
              onChange={(checked) => choose.mutate({ ...preferences, [key]: checked })}
            />
          ))}
      </Rows>
      {devices.length > 0 && (
        <Rows label="Devices with notifications">
          {devices.map((d) => (
            <Row key={d.id} title={d === here ? `${d.name} (this one)` : d.name} hint={`Ahoy opened ${ago(d.seen_at)}`}>
              <Menu
                label={`More about ${d.name}`}
                disabled={test.isPending || off.isPending}
                items={[
                  { label: 'Send a test', onSelect: () => test.mutate(d.id) },
                  { label: 'Turn off', danger: true, onSelect: () => off.mutate(d.id) },
                ]}
              />
            </Row>
          ))}
        </Rows>
      )}
      <FormError error={on.error ?? off.error ?? test.error ?? choose.error} />
    </Section>
  )
}

function ThisDevice({ on, pending, onChange }: { on: boolean; pending: boolean; onChange: (on: boolean) => void }) {
  const title = 'On this device'
  const way = useWayToInstall()
  if (!canPush()) {
    return (
      <Row
        title={title}
        hint={way === 'share' ? 'Install Ahoy first, as it says below, and turn them on there.' : 'This browser cannot show them.'}
      />
    )
  }
  if (Notification.permission === 'denied') {
    return <Row title={title} hint="They are blocked for Ahoy. Allow them in the settings of your browser or your phone, and come back." />
  }
  return <SwitchRow title={title} hint="From every server you are in." checked={on} disabled={pending} onChange={onChange} />
}
