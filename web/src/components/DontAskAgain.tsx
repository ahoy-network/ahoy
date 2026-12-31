import type { ReactNode } from 'react'

/** Goes with an approval: from now on, the agent does the same there by itself. */
export function DontAskAgain({ checked, disabled, onChange, children }: { checked: boolean; disabled: boolean; onChange: (on: boolean) => void; children: ReactNode }) {
  return (
    <label className="flex w-fit items-center gap-2 text-[13px] finger:min-h-11">
      <input type="checkbox" className="size-4 shrink-0 accent-primary" checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />
      <span className="min-w-0">{children}</span>
    </label>
  )
}
