import { useId } from 'react'

interface ControlProps {
  id: string
  'aria-describedby'?: string
}

/** A labelled form control, with an optional hint. */
export function Field({
  label,
  hint,
  children,
}: {
  label: string
  hint?: string
  children: (props: ControlProps) => React.ReactNode
}) {
  const id = useId()
  return (
    <div className="space-y-1.5">
      <label htmlFor={id} className="block text-[13px] font-medium">
        {label}
      </label>
      {children({ id, 'aria-describedby': hint ? `${id}-hint` : undefined })}
      {hint && (
        <p id={`${id}-hint`} className="text-[13px] text-muted-foreground">
          {hint}
        </p>
      )}
    </div>
  )
}

/** Why the last attempt failed, if it did. */
export function FormError({ error }: { error: Error | null }) {
  if (!error) return null
  return (
    <p role="alert" className="text-sm text-destructive">
      {error.message}
    </p>
  )
}
