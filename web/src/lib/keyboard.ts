// Less than this is a bar of the browser that comes or goes, not a keyboard.
const KEYBOARD = 120
// With less than this left, the name of a conversation would leave no place for what is said in it.
const TIGHT = 320

/**
 * The keyboard of a phone covers the page and pushes it up, with the header and what was just said. While it is open
 * the app takes only what is left to see (`--seen`), and `data-keyboard` tells the styles, with `data-tight` when that
 * is little.
 */
export function startKeyboard(): void {
  const seen = window.visualViewport
  if (!seen) return
  const root = document.documentElement
  const look = () => {
    // A page outside of the app scrolls whole, and the phone already takes it to the field. Zooming in also leaves less
    // to see, and that is not a keyboard.
    const open =
      !!document.querySelector('[data-shell]') &&
      Math.abs(seen.scale - 1) < 0.01 &&
      root.clientHeight - seen.height > KEYBOARD
    root.toggleAttribute('data-keyboard', open)
    root.toggleAttribute('data-tight', open && seen.height < TIGHT)
    if (!open) {
      root.style.removeProperty('--seen')
      root.style.removeProperty('--seen-from')
      return
    }
    const height = `${seen.height}px`
    if (root.style.getPropertyValue('--seen') !== height) {
      root.style.setProperty('--seen', height)
      document.activeElement?.scrollIntoView({ block: 'nearest' })
    }
    window.scrollTo(0, 0)
    // A dialog does not move with the page, so it is told where what one sees begins.
    root.style.setProperty('--seen-from', `${seen.offsetTop}px`)
  }
  seen.addEventListener('resize', look)
  seen.addEventListener('scroll', look)
}
