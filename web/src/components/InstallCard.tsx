import { Row, Rows } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { install, useWayToInstall } from '@/lib/install'

const STEPS = {
  share:
    'Tap Share in the browser, then Add to Home Screen. If you do not see one of them, it is under the three dots. Open Ahoy from its new icon and sign in there.',
  menu: 'Open the menu of the browser and tap Install or Add to Home screen.',
}

/** Puts Ahoy among the apps of this device. It is not there when it cannot, or already is. */
export function InstallCard() {
  const way = useWayToInstall()
  if (!way) return null
  return (
    <Section title="Install Ahoy" about="It gets its own icon and opens without the browser around it.">
      <Rows label="Install Ahoy">
        <Row title="On this device" hint={way === 'button' ? 'Your browser asks you to confirm.' : STEPS[way]}>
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
