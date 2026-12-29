import { Row, Rows } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { install, STEPS, useWayToInstall } from '@/lib/install'

/** Puts Ahoy among the apps of this device. It is not there when it cannot, or already is. */
export function InstallCard() {
  const way = useWayToInstall()
  if (!way) return null
  return (
    <Section title="Install Ahoy" about="It gets its own icon and opens without the browser around it.">
      <Rows label="Install Ahoy">
        <Row title="On this device" hint={STEPS[way]}>
          {way === 'button' && (
            <Button size="sm" onClick={() => void install()}>
              Install
            </Button>
          )}
        </Row>
      </Rows>
    </Section>
  )
}
