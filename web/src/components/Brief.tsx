import { brief } from '@/lib/activity'
import { cn } from '@/lib/utils'

/** How long ago something was, in as few letters as possible. */
export function Brief({ at, className }: { at: string; className?: string }) {
  return (
    <time dateTime={at} title={new Date(at).toLocaleString('en')} className={cn('shrink-0 text-xs text-faint', className)}>
      {brief(at)}
    </time>
  )
}
