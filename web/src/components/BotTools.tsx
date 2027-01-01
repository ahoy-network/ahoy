import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useId, useRef, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { ConfirmDialog } from '@/components/ConfirmButton'
import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { Row, Rows } from '@/components/Rows'
import { Section } from '@/components/Section'
import { SettingField } from '@/components/SettingField'
import { ChooseMode, ToolRules } from '@/components/ToolRules'
import { Button } from '@/components/ui/button'
import { Menu } from '@/components/ui/menu'
import { connectBotTool, disconnectBotTool, fetchBotTools, signInToBotTool, type BotTool, type ToolMode, type Workspace } from '@/lib/api'
import { Permission } from '@/lib/permissions'
import { botToolsKey, MODES, needs } from '@/lib/tools'

type Bot = Pick<Workspace, 'id' | 'name'>

/** What a bot may use besides Ahoy, for who is in charge of it. */
export function BotTools({ bot }: { bot: Bot }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const queryKey = botToolsKey(bot.id)
  const tools = useQuery({ queryKey, queryFn: () => fetchBotTools(bot.id) })
  const [choosing, setChoosing] = useState(false)
  const [linking, setLinking] = useState<BotTool>()
  const [ruling, setRuling] = useState<BotTool>()
  const [removing, setRemoving] = useState<BotTool>()
  const [params, setParams] = useSearchParams()
  const how = params.get('sign_in')
  const from = tools.data?.find((t) => t.id === params.get('tool'))
  // One comes back from another site, and this is far down the page.
  const top = useRef<HTMLDivElement>(null)
  const back = Boolean(how) && tools.isSuccess
  useEffect(() => {
    if (back) top.current?.scrollIntoView({ block: 'center' })
  }, [back])
  const close = () => {
    setLinking(undefined)
    setRemoving(undefined)
    remove.reset()
  }
  const done = () => {
    setChoosing(false)
    if (how) setParams({}, { replace: true })
    close()
    return client.invalidateQueries({ queryKey })
  }
  const remove = useMutation({ mutationFn: (id: string) => disconnectBotTool(bot.id, id), onSuccess: done })
  const writes = can(Permission.WorkspaceWrite)
  const has = tools.data?.filter((t) => t.connected) ?? []
  const add = writes && (
    <Button size="sm" variant={has.length > 0 ? 'outline' : 'default'} onClick={() => setChoosing(true)}>
      Add
    </Button>
  )
  return (
    <div ref={top}>
      <Section title="Tools" about="What else it can use when it answers." actions={has.length > 0 && add}>
        {tools.data && has.length === 0 && (
          <Rows label="Tools">
            <Row title="No tools yet" hint="Connect it to your issues, your documents or a system of yours.">
              {add}
            </Row>
          </Rows>
        )}
        {has.length > 0 && (
          <Rows label="Tools">
            {has.map((t) => (
              <Row key={t.id} title={t.title} hint={<Standing tool={t} bot={bot.name} />}>
                {writes && t.state === 'denied' && (t.asks.length > 0 || t.signs_in) && (
                  <Button
                    size="sm"
                    variant="outline"
                    aria-label={t.signed_in ? `Sign in again to ${t.title}` : `Change the access of ${t.title}`}
                    onClick={() => setLinking(t)}
                  >
                    {t.signed_in ? 'Sign in again…' : 'Change its access…'}
                  </Button>
                )}
                {writes && (
                  <Menu
                    label={`More about ${t.title}`}
                    items={[
                      { label: 'What it may do…', onSelect: () => setRuling(t) },
                      ...(t.asks.length > 0 || t.signs_in ? [{ label: 'Change its access…', onSelect: () => setLinking(t) }] : []),
                      { label: 'Remove…', danger: true, onSelect: () => setRemoving(t) },
                    ]}
                  />
                )}
              </Row>
            ))}
          </Rows>
        )}
        {from && (how === 'denied' || how === 'failed') && (
          <p role="alert" className="text-[13px] text-attention">
            {how === 'denied' ? `You did not let Ahoy in to ${from.title}. ` : `The sign-in to ${from.title} did not finish. Try it again. `}
            {from.connected ? 'What it had stays as it was.' : `${bot.name} is not connected to it.`}
          </p>
        )}
        <FormError error={tools.error} />
        {choosing && !linking && <Choose bot={bot} tools={tools.data ?? []} onChoose={setLinking} onClose={() => setChoosing(false)} />}
        {linking && <Connect bot={bot} tool={linking} onDone={done} onClose={close} />}
        {ruling && <ToolRules bot={bot} tool={ruling} onClose={() => setRuling(undefined)} />}
        {removing && (
          <ConfirmDialog
            title={`Remove ${removing.title} from ${bot.name}?`}
            action="Remove"
            danger
            pending={remove.isPending}
            error={remove.error}
            onConfirm={() => remove.mutate(removing.id)}
            onClose={close}
          >
            It can no longer use it{(removing.asks.length > 0 || removing.signed_in) && ', and the access you gave it is deleted from Ahoy'}.
          </ConfirmDialog>
        )}
      </Section>
    </div>
  )
}

/** How it went to the bot the last time. */
function Standing({ tool: t, bot }: { tool: BotTool; bot: string }) {
  switch (t.state) {
    case 'ok':
      return [
        may(t),
        t.signed_in ? 'With an account' : t.asks.some((a) => a.type === 'secret' && a.chosen) && 'With a key',
        `${t.tools} ${t.tools === 1 ? 'tool' : 'tools'}`,
      ]
        .filter(Boolean)
        .join(' · ')
    case 'denied':
      if (t.signed_in) return <span className="text-attention">The sign-in has ended. Until someone signs in again, {bot} answers without it.</span>
      return (
        <span className="text-attention">
          It does not accept {t.asks.some((a) => a.chosen) ? 'the access you gave it' : `${bot} without a key`}. Until you change it, {bot} answers without it.
        </span>
      )
    case 'unreachable':
      return <span className="text-attention">It cannot be reached. {bot} answers without it, and keeps trying.</span>
    case 'outdated':
      return (
        <span className="text-attention">
          {bot} runs a version of ahoy that cannot ask for permission, so it does not get it. Update its image, or let it do everything on its own.
        </span>
      )
    default:
      return `Not tried yet. ${bot} tries it as soon as it is running.`
  }
}

/** What it may do there, in a few words. */
function may({ mode, exceptions }: BotTool): string {
  const many = Object.keys(exceptions).length
  const general = MODES.find((m) => m.value === mode)?.short ?? ''
  return many === 0 ? general : `${general}, with ${many} ${many === 1 ? 'exception' : 'exceptions'}`
}

function Choose({ bot, tools, onChoose, onClose }: { bot: Bot; tools: BotTool[]; onChoose: (t: BotTool) => void; onClose: () => void }) {
  const { can } = useAuth()
  const admin = can(Permission.AdminAccess)
  return (
    <Dialog title={`Add tools to ${bot.name}`} onClose={onClose}>
      {tools.length > 0 ? (
        <Rows label="Tools of this server">
          {tools.map((t) => (
            <Row key={t.id} title={t.title} hint={`${t.about} ${needs(t)}.`}>
              {t.connected ? (
                <span className="text-[13px] text-muted-foreground">Added</span>
              ) : (
                <Button size="sm" variant="outline" aria-label={`Add ${t.title}`} onClick={() => onChoose(t)}>
                  Add
                </Button>
              )}
            </Row>
          ))}
        </Rows>
      ) : (
        <p>This server has no tools for its bots yet.</p>
      )}
      <p className="text-[13px] text-muted-foreground">
        {tools.length > 0 && 'Missing one? '}
        {admin ? (
          <Link to="/admin/tools" className="text-link underline-offset-4 hover:underline">
            Add it in the settings of the server
          </Link>
        ) : (
          'An administrator adds it in the settings of the server'
        )}
        .
      </p>
    </Dialog>
  )
}

function Connect({ bot, tool: t, onDone, onClose }: { bot: Bot; tool: BotTool; onDone: () => unknown; onClose: () => void }) {
  const form = useId()
  // Whoever uses a key goes on with one, unless they say otherwise.
  const [byKey, setByKey] = useState(!t.signs_in || t.asks.some((a) => a.type === 'secret' && a.chosen))
  const [drafts, setDrafts] = useState<Record<string, string | null>>({})
  const [mode, setMode] = useState<ToolMode>('ask')
  // One that is connected keeps what it may do: it is changed by itself.
  const first = t.connected ? undefined : mode
  const save = useMutation({ mutationFn: () => connectBotTool(bot.id, t.id, drafts, first), onSuccess: onDone })
  const signIn = useMutation({ mutationFn: () => signInToBotTool(bot.id, t.id, first), onSuccess: (url) => window.location.assign(url) })
  const missing = t.asks.some((a) => a.required && !a.default && (a.id in drafts ? !drafts[a.id]?.trim() : !a.chosen))
  const closed = t.sign_in === 'app' && !t.signs_in && t.asks.length === 0
  const required = t.asks.some((a) => a.required)
  return (
    <Dialog
      title={t.connected ? `Access of ${bot.name} to ${t.title}` : `Connect ${t.title} to ${bot.name}`}
      onClose={onClose}
      actions={
        <>
          <Button variant="ghost" onClick={onClose}>
            {closed ? 'Close' : 'Cancel'}
          </Button>
          {!closed && !byKey && (
            // It stays disabled while the browser goes there.
            <Button disabled={signIn.isPending || signIn.isSuccess} onClick={() => signIn.mutate()}>
              {t.signed_in ? 'Sign in again' : `Sign in to ${t.title}`}
            </Button>
          )}
          {!closed && byKey && (
            <Button
              type="submit"
              form={form}
              disabled={missing || save.isPending || (t.connected && Object.keys(drafts).length === 0)}
            >
              {t.connected ? 'Save' : 'Connect'}
            </Button>
          )}
        </>
      }
    >
      <p>{t.about}</p>
      {closed && <p>People sign in to {t.title}, and an administrator has to set that up first, in the settings of the server, under Tools.</p>}
      {!closed && !byKey && (
        <p>
          {t.title} opens, you choose an account and you come back here. {bot.name} then does there what that account may do.
        </p>
      )}
      {byKey && (
        <form
          id={form}
          aria-label="Access"
          onSubmit={(e) => {
            e.preventDefault()
            save.mutate()
          }}
        >
          <fieldset disabled={save.isPending} className="min-w-0 space-y-4">
            {t.asks.map((a) => (
              <SettingField
                key={a.id}
                setting={a}
                draft={drafts[a.id]}
                onChange={(v) =>
                  setDrafts((was) => {
                    const rest = Object.fromEntries(Object.entries(was).filter(([id]) => id !== a.id))
                    return v === undefined ? rest : { ...rest, [a.id]: v }
                  })
                }
              />
            ))}
          </fieldset>
        </form>
      )}
      {t.signs_in && t.asks.length > 0 && (
        <Button
          variant="link"
          size="sm"
          className="px-0"
          onClick={() => {
            setByKey(!byKey)
            save.reset()
            signIn.reset()
          }}
        >
          {byKey ? 'Sign in with an account instead' : required ? 'Use a key instead' : 'Continue without an account'}
        </Button>
      )}
      {!closed && !t.connected && <ChooseMode bot={bot.name} tool={t.title} value={mode} onChange={setMode} />}
      {!closed && (t.asks.length > 0 || t.signs_in) && (
        <p className="rounded-md bg-hover px-3 py-2.5 text-[13px]">
          Everyone who can write to {bot.name} uses it with this access. {byKey ? 'Give it no more than they may do.' : 'Choose an account that can do no more than they may, not your own.'}
        </p>
      )}
      {!t.reviewed && <p className="text-[13px] text-muted-foreground">Nobody at Ahoy has checked this one. It is at {t.host}, and an administrator of this server added it.</p>}
      {!t.reviewed && !closed && !byKey && t.sign_in_at !== t.host && (
        <p className="text-[13px] text-attention">
          You sign in at {t.sign_in_at}, and Ahoy gives that access to {t.host}. Go on only if you know that both are of the same people.
        </p>
      )}
      <FormError error={save.error ?? signIn.error} />
    </Dialog>
  )
}
