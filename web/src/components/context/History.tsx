import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'

import { Diff } from '@/components/context/Diff'
import { SignedBy } from '@/components/context/SignedBy'
import { FormError } from '@/components/Field'
import { PagedList } from '@/components/PagedList'
import { Badge } from '@/components/ui/badge'
import { Markdown } from '@/components/Markdown'
import { Button } from '@/components/ui/button'
import { Select } from '@/components/ui/select'
import {
  fetchContextVersion,
  fetchContextVersions,
  revertContext,
  type ContextEntry,
  type ContextOf,
  type ContextVersion,
} from '@/lib/api'
import { contextKeys, SECTIONS } from '@/lib/context'
import { usePaged } from '@/lib/paged'

interface Props {
  of: ContextOf
  current: ContextVersion
  canEdit: boolean
  onChanged: (now?: ContextVersion) => void
}

/** Every version of a section: what each one changed, and how to bring it back. */
export function History(props: Props) {
  const { of, current } = props
  const [open, setOpen] = useState<number>()
  const versions = usePaged(contextKeys.versions(of, current.section), (offset) =>
    fetchContextVersions(of, current.section, offset),
  )
  return (
    <PagedList query={versions} label={`Versions of ${SECTIONS[current.section].title}`} empty="No versions yet.">
      {(v) => (
        <Row {...props} entry={v} open={open === v.version} onToggle={() => setOpen(open === v.version ? undefined : v.version)} />
      )}
    </PagedList>
  )
}

function Row({
  of,
  current,
  canEdit,
  onChanged,
  entry,
  open,
  onToggle,
}: Props & { entry: ContextEntry; open: boolean; onToggle: () => void }) {
  const { version, reverted_from } = entry
  const revert = useMutation({
    mutationFn: () => revertContext(of, entry.section, current.version, version),
    onSuccess: onChanged,
    onError: () => onChanged(), // someone may have changed it meanwhile
  })
  return (
    <>
      <div className="min-w-0">
        <p className="flex items-center gap-2 text-sm font-medium">
          Version {version}
          {version === current.version && <Badge variant="secondary">Current</Badge>}
        </p>
        <SignedBy version={entry} />
        {reverted_from && <p className="text-sm text-muted-foreground">Brought back version {reverted_from}</p>}
      </div>
      <div className="flex gap-2">
        <Button
          variant="outline"
          size="sm"
          aria-expanded={open}
          aria-label={`Compare version ${version}`}
          onClick={onToggle}
        >
          {open ? 'Close' : 'Compare'}
        </Button>
        {canEdit && version < current.version && (
          <Button
            variant="outline"
            size="sm"
            aria-label={`Bring back version ${version}`}
            disabled={revert.isPending}
            onClick={() => revert.mutate()}
          >
            Bring back
          </Button>
        )}
      </div>
      <FormError error={revert.error} />
      {open && <Comparison of={of} current={current} version={version} />}
    </>
  )
}

type Against = 'previous' | 'current' | 'none'

function Comparison({ of, current, version }: { of: ContextOf; current: ContextVersion; version: number }) {
  const [against, setAgainst] = useState<Against>('previous')
  const chosen = useVersion(of, current, version)
  const before = useVersion(of, current, version - 1)
  const other = against === 'current' ? current : before.data

  return (
    <div className="w-full space-y-2">
      <Select<Against>
        aria-label={`Compare version ${version} with`}
        value={against}
        options={[
          { value: 'previous', label: 'What it changed' },
          ...(version < current.version ? [{ value: 'current' as const, label: 'What has changed since' }] : []),
          { value: 'none', label: 'Its whole text' },
        ]}
        onChange={setAgainst}
      />
      <FormError error={chosen.error ?? before.error} />
      {chosen.data && against === 'none' && (
        <div className="max-h-96 overflow-y-auto rounded-md border px-3 py-2">
          <Markdown text={chosen.data.body || 'Empty.'} />
        </div>
      )}
      {chosen.data && other && against === 'previous' && (
        <Diff label={`What version ${version} changed`} from={other.body} to={chosen.data.body} />
      )}
      {chosen.data && other && against === 'current' && (
        <Diff label={`What has changed since version ${version}`} from={chosen.data.body} to={other.body} />
      )}
    </div>
  )
}

function useVersion(of: ContextOf, { section }: ContextVersion, version: number) {
  return useQuery({
    queryKey: contextKeys.version(of, section, version),
    // Before the first one there was nothing.
    queryFn: () => (version === 0 ? { section, version, body: '' } : fetchContextVersion(of, section, version)),
    staleTime: Infinity,
  })
}
