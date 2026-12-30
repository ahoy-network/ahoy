/**
 * The name of a button that only has an icon, over it while one points at it. It goes in the button, which is
 * `group/tip relative` and says its name to a screen reader by itself.
 */
export function Tip({ children }: { children: string }) {
  return (
    <span
      aria-hidden
      className="pointer-events-none absolute right-0 bottom-full mb-1.5 rounded-md bg-primary px-2 py-1 text-xs whitespace-nowrap text-primary-foreground opacity-0 transition-opacity group-hover/tip:opacity-100 group-hover/tip:delay-200 group-focus-visible/tip:opacity-100 group-aria-expanded/tip:opacity-0"
    >
      {children}
    </span>
  )
}
