import { history, isolateHistory, redo, standardKeymap, undo } from '@codemirror/commands'
import { Compartment, EditorSelection, EditorState, Facet, Prec, type Extension } from '@codemirror/state'
import {
  Decoration,
  EditorView,
  keymap,
  placeholder as placeholderOf,
  ViewPlugin,
  type DecorationSet,
  type ViewUpdate,
} from '@codemirror/view'
import { useEffectEvent, useImperativeHandle, useLayoutEffect, useRef, type Ref, type RefObject } from 'react'
import { flushSync } from 'react-dom'

import type { Mention } from '@/lib/api'
import { looksOf } from '@/lib/looks'
import { cn } from '@/lib/utils'
import { composes, FORMATTED, onBreakKey, onFormatKey, onPasteLink } from '@/lib/writing'

const NOBODY: Mention[] = []
const AT_ONCE = 4_000 // characters: a longer text gets its looks when one stops writing
const PAUSE = 150 // ms

const people = Facet.define<Mention[], Mention[]>({ combine: (all) => all[0] ?? NOBODY })

/** Shows the format of what is written, with its marks still there. */
const looks = ViewPlugin.fromClass(
  class {
    decorations: DecorationSet
    private timer?: ReturnType<typeof setTimeout>
    private late = false

    constructor(private view: EditorView) {
      this.decorations = this.read()
    }

    update({ docChanged, startState, state, changes }: ViewUpdate) {
      if (docChanged && state.doc.length > AT_ONCE) {
        this.decorations = this.decorations.map(changes)
        clearTimeout(this.timer)
        this.timer = setTimeout(() => {
          this.late = true
          this.view.dispatch({})
        }, PAUSE)
      } else if (docChanged || this.late || startState.facet(people) !== state.facet(people)) {
        clearTimeout(this.timer)
        this.late = false
        this.decorations = this.read()
      }
    }

    destroy() {
      clearTimeout(this.timer)
    }

    private read() {
      const { doc } = this.view.state
      return Decoration.set(
        looksOf(doc.toString(), this.view.state.facet(people)).map(({ from, to, as, line }) =>
          line ? Decoration.line({ class: as }).range(from) : Decoration.mark({ class: as }).range(from, to),
        ),
        true,
      )
    }
  },
  { decorations: (plugin) => plugin.decorations },
)

const theme = EditorView.theme({
  '&': { maxHeight: 'inherit', minHeight: 'inherit' },
  '&.cm-focused': { outline: 'none' },
  '.cm-scroller': { fontFamily: 'inherit', lineHeight: 'inherit', overflowX: 'hidden' },
  '.cm-content': { padding: '0', caretColor: 'currentColor' },
  '.cm-line': { padding: '0' },
  '.cm-placeholder': {
    color: 'var(--fg-faint)',
    maxWidth: '100%',
    overflow: 'hidden',
    textOverflow: 'ellipsis',
    whiteSpace: 'nowrap',
  },
  '[data-placeholder]::before': { content: 'attr(data-placeholder)' },
})

const settings = new Compartment()

/** A placeholder that is not text of the page: the keyboard of a phone would take it for what one wrote, and suggest it. */
function shown(placeholder: string): HTMLElement {
  const el = document.createElement('span')
  el.dataset.placeholder = placeholder
  return el
}

const written = (text: string) => text.replace(/\r\n?/g, '\n')

export interface EditorProps {
  ref?: Ref<EditorView | null>
  value: string
  onWrite: (text: string, caret: number) => void
  /** The caret moved, without writing. */
  onCaret?: (caret: number) => void
  /** Before the box does anything with a key. Says whether that was all. */
  onKey?: (e: KeyboardEvent, view: EditorView) => boolean
  onPaste?: (e: ClipboardEvent) => boolean
  placeholder?: string
  autoFocus?: boolean
  readOnly?: boolean
  hidden?: boolean
  /** Who may be called in it. */
  mentions?: Mention[]
  /** The room around the text goes in `[&_.cm-content]`, so that one can click on it. */
  className?: string
  'aria-label': string
  'aria-autocomplete'?: 'list'
  'aria-controls'?: string
  'aria-activedescendant'?: string
}

/** The editor of a `TextBox`, which comes after the first page. */
export function Editor({
  ref,
  value,
  onWrite,
  onCaret,
  onKey,
  onPaste,
  placeholder,
  autoFocus,
  readOnly = false,
  hidden,
  mentions = NOBODY,
  className,
  'aria-label': label,
  'aria-autocomplete': autocomplete,
  'aria-controls': controls,
  'aria-activedescendant': active,
  startAt,
}: EditorProps & { /** Where the caret was in what this takes the place of, if one was writing there. */ startAt?: RefObject<number | undefined> }) {
  const host = useRef<HTMLDivElement>(null)
  const editor = useRef<{ view: EditorView; base: Extension } | null>(null)

  // At once: the next key is decided with what the page knows of the text.
  const updated = useEffectEvent(({ docChanged, selectionSet, state }: ViewUpdate) => {
    const caret = state.selection.main.from
    if (docChanged) flushSync(() => onWrite(state.doc.toString(), caret))
    else if (selectionSet) flushSync(() => onCaret?.(caret))
  })
  const keyed = useEffectEvent((e: KeyboardEvent, view: EditorView) => {
    if (composes(e)) return false
    if (onKey?.(e, view)) return true
    if (view.state.readOnly) return false
    if (e.key !== 'Enter') return onFormatKey(e, view)
    onBreakKey(view)
    return true
  })
  const pasted = useEffectEvent((e: ClipboardEvent, view: EditorView) => {
    if (view.state.readOnly) return true
    // Without a text there is nothing to put in place of what is selected.
    return onPasteLink(e, view) || !!onPaste?.(e) || !e.clipboardData?.getData('text/plain')
  })
  const set = () => [
    EditorState.readOnly.of(readOnly),
    people.of(mentions),
    placeholder ? placeholderOf(shown(placeholder)) : [],
    EditorView.contentAttributes.of({
      'aria-label': label,
      ...(placeholder && { 'aria-placeholder': placeholder }),
      ...(autocomplete && { 'aria-autocomplete': autocomplete }),
      ...(controls && { 'aria-controls': controls }),
      ...(active && { 'aria-activedescendant': active }),
    }),
  ]
  const open = useEffectEvent((parent: HTMLElement) => {
    // Copying nothing would take the whole line, and a file would be read into the text.
    const nothing = (_: Event, view: EditorView) => view.state.selection.main.empty
    const base = [
      history(),
      Prec.highest(
        EditorView.domEventHandlers({
          keydown: (e, view) => keyed(e, view),
          paste: (e, view) => pasted(e, view),
          copy: nothing,
          cut: nothing,
          // Or the browser would leave the page to open the file.
          dragover: (e) => !!e.dataTransfer?.types.includes('Files'),
          drop: (e) => !!e.dataTransfer?.files.length,
        }),
      ),
      keymap.of([
        { key: 'Mod-z', run: undo, shift: redo, preventDefault: true },
        { key: 'Mod-y', run: redo, preventDefault: true },
        ...standardKeymap,
      ]),
      EditorView.contentAttributes.of({
        spellcheck: 'true',
        autocorrect: 'on',
        autocapitalize: 'sentences',
        writingsuggestions: 'true',
      }),
      EditorView.lineWrapping,
      EditorView.updateListener.of((update) => updated(update)),
      // A format is undone by itself, and nothing else with it.
      EditorState.transactionExtender.of((tr) => (tr.isUserEvent(FORMATTED) ? { annotations: isolateHistory.of('full') } : null)),
      looks,
      theme,
    ]
    const doc = written(value)
    const caret = startAt?.current
    const state = EditorState.create({
      doc,
      selection: EditorSelection.cursor(Math.min(caret ?? doc.length, doc.length)),
      extensions: [base, settings.of(set())],
    })
    const view = new EditorView({ parent, state })
    if (autoFocus || caret !== undefined) view.focus()
    return { view, base }
  })

  useLayoutEffect(() => {
    const opened = open(host.current!)
    editor.current = opened
    return () => {
      editor.current = null
      opened.view.destroy()
    }
  }, [])
  useImperativeHandle(ref, () => editor.current!.view, [])

  const configure = useEffectEvent(() => editor.current!.view.dispatch({ effects: settings.reconfigure(set()) }))
  useLayoutEffect(() => configure(), [readOnly, mentions, placeholder, label, autocomplete, controls, active])

  const follow = useEffectEvent(() => {
    const { view, base } = editor.current!
    const doc = written(value)
    if (doc === view.state.doc.toString()) return
    // Another text is another beginning: undoing does not bring back what was sent.
    view.setState(
      EditorState.create({
        doc,
        selection: EditorSelection.cursor(doc.length),
        extensions: [base, settings.of(set())],
      }),
    )
  })
  useLayoutEffect(() => follow(), [value])

  return <div ref={host} hidden={hidden} className={cn('overflow-hidden', className)} />
}
