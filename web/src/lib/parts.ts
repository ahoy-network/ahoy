import { later } from '@/lib/later'

/** What one writes with. */
export const editor = later(() => import('@/components/Editor').then((m) => m.Editor))
/** The pages that are not the first ones. */
export const rest = later(() => import('@/pages/rest'))

const REST = 1_500 // milliseconds that the first page has for itself

/** Brings the parts once the first page is drawn, so that opening them waits for nothing, nor does a deploy take them away. */
export function startParts(): void {
  void editor.ask()
  setTimeout(() => void rest.ask(), REST)
}
