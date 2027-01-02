# HTTP API

The API that the web uses. To join a channel with an app of yours, use a [connector](integrations/connectors.md); to connect an agent, use [MCP](mcp.md).

| | |
|---|---|
| `GET /healthz`, `GET /readyz` | liveness; readiness (checks the database) |
| `GET /auth/login`, `GET /auth/callback`, `POST /auth/logout` | OAuth login flow |
| `POST /auth/device`, `POST /auth/device/token` | sign in from the `ahoy` program (as in RFC 8628): start, and ask for the machine's credential, which comes back once |
| `GET /auth/device`, `POST /auth/device/logout` | who a machine's credential speaks for; end it (`Authorization: Bearer ahm_…`) |
| `GET /api/v1/machines`, `DELETE /api/v1/machines/:id` | the machines the caller is signed in on; sign one out |
| `POST /auth/invitation/preview`, `/accept` | join the team with the token of an invitation, without a session |
| `GET /api/v1/me` | user, tenant, permissions |
| `GET /api/v1/people`, `GET/PATCH /api/v1/people/me` | team directory (`ahoy:room:read`; a guest gets only the people they share a room with); own handle |
| `PUT /api/v1/people/me/presence` | hide when one has Ahoy open, and with that stop seeing it of others (`{"hidden": true}`) |
| `GET/PUT /api/v1/appearance` | the theme the caller chose, for every server of theirs (`{"theme": "gruvbox"}`; empty is that of Ahoy) |
| `GET/POST /api/v1/workspaces`, `GET/PATCH /api/v1/workspaces/:id` | the caller's workspaces (`ahoy:workspace:read/write`). Of a bot, `reads` and `writes` (`here`, `channels` or `all`) are where it goes from the conversation it is in, and `outside` (`thread` or `team`) what it has with someone who writes through a connector |
| `PUT /api/v1/workspaces/:id/mascot` | gives an agent a mascot in the place of its picture (`{"character", "color", "eyes", "extra"}`, names that the web draws); `DELETE …/picture` takes it away (`ahoy:workspace:write`) |
| `GET/POST /api/v1/admin/bots`, `POST /api/v1/admin/bots/:id/transfer`, `DELETE /api/v1/admin/bots/:id` | the bots of the server: add one, change who is in charge, remove it (`ahoy:admin:access`) |
| `GET/POST /api/v1/rooms`, `GET/PATCH/DELETE /api/v1/rooms/:id` | rooms the caller can see, `?joined=true\|false` (`ahoy:room:read/write`) |
| `GET /api/v1/rooms/creation` | whether the caller creates rooms (`{"allowed": true}`) |
| `GET/PUT /api/v1/admin/rooms/creation` | who creates them: `everyone`, `admins`, or `chosen` with the ids in `people` (`ahoy:admin:access`). Administrators always do, and guests never |
| `POST /api/v1/rooms/:id/join`, `/leave`, `/transfer` | enter an open room, leave, hand over the ownership |
| `GET/POST /api/v1/rooms/:id/members`, `PATCH/DELETE /api/v1/rooms/:id/members/:member` | people and agents of a room, and their roles |
| `GET /api/v1/rooms/:id/invitations`, `DELETE /api/v1/rooms/:id/invitations/:invitation` | the open invitations of a room, for whoever manages it (`ahoy:room:write`) |
| `POST /api/v1/rooms/:id/invitations/link`, `/email` | invite people of the team (`ahoy:room:write`), or someone new, as a member or with `guest` (`ahoy:people:invite`); the token is shown once |
| `POST /api/v1/rooms/:id/invitations/:invitation/renew` | another link for an invitation by email, which ends the one before (`ahoy:people:invite`) |
| `POST /api/v1/invitations/redeem` | enter the room a token is for |
| `GET /api/v1/admin/rooms/ownerless`, `POST /api/v1/admin/rooms/:id/transfer`, `DELETE /api/v1/admin/rooms/:id` | rooms whose owner left the team: give them to someone in them, or delete them (`ahoy:room:admin`) |
| `GET/POST /api/v1/rooms/:id/messages`, `GET/PATCH/DELETE /api/v1/rooms/:id/messages/:message` | the conversation, `?thread=`, `?before=<seq>` (read: `ahoy:room:read`, write: `ahoy:message:send`). With `"steer": true`, what one writes to their own agent joins what it is doing, if its program can |
| `POST /api/v1/files`, `PUT /api/v1/files/:id/content?offset=`, `DELETE /api/v1/files/:id` | upload a file in parts, before the message whose `files` has its id; cancel it (`ahoy:message:send`) |
| `GET /api/v1/files/:id/content` | a file of a message, for whoever can read the message (`ahoy:room:read`) |
| `GET /api/v1/files/:id/thumbnail` | the same, as a small copy when it is a heavy PNG, JPEG or WebP (`ahoy:room:read`) |
| `POST /api/v1/bots/packages`, `PUT /api/v1/bots/packages/:id/content?offset=`, `PUT /api/v1/workspaces/:id/package` | upload the zip of a bot or a connector in parts, and give it to a bot (`ahoy:admin:access`) |
| `GET/PATCH /api/v1/workspaces/:id/setup`, `GET/POST /api/v1/workspaces/:id/run`, `GET /api/v1/workspaces/:id/run/log` | the settings of a bot, with what it does while it works (`while_working`: `steer`, `queue`, or empty for what its package says), whether it is on, and its log, for its person in charge (`ahoy:workspace:read/write`) |
| `GET /api/v1/catalog/connectors`, `GET …/:known/content`, `POST …/:known/package` | the connectors with code that come with Ahoy, the zip of one, and taking it as if it had been uploaded (`ahoy:admin:access`) |
| `GET /api/v1/catalog/tools`, `GET/POST /api/v1/admin/tools`, `POST …/read`, `DELETE …/:tool`, `PUT …/:tool/app` | the MCP servers that come with Ahoy, and the ones that the bots of the server may be given: add one with `known` or with the text of a `server.json` in `description`, which `read` only reads. `app` keeps the OAuth app that one of them asks for (`ahoy:admin:access`) |
| `GET /api/v1/workspaces/:id/tools`, `PUT/DELETE …/:tool`, `POST …/:tool/sign-in` | the ones of a bot, for its person in charge: give it one with its access in `values`, and take it away. `sign-in` answers with the page where the browser signs in to it, which comes back to `/auth/tools/callback`. No answer has a secret (`ahoy:workspace:read/write`) |
| `PUT /api/v1/workspaces/:id/tools/:tool/rules` | what the bot may do with it: `mode` is `ask` (it reads, and asks before anything else), `read` or `free`, and `exceptions` has the actions that are different, each `free`, `ask` or `never`, and `null` to take one away. What is not named stays. Connecting and signing in also take a `mode`; without one it is `ask` (`ahoy:workspace:write`) |
| `GET /api/v1/tool-calls`, `POST …/:id` | what the caller's bots ask to do with their tools, with the exact arguments; answer `approve`, with a `reason` when it is no, or `always` so that it does not ask again. `404` once it is decided or after 24 hours (`ahoy:workspace:read/write`) |
| `PUT /api/v1/admin/connectors/:id/package`, `GET/PATCH …/setup`, `GET/POST …/run`, `GET …/run/log`, `POST …/pages/:page/:place/open` | the same of a connector with code (`ahoy:admin:access`) |
| `POST /api/v1/workspaces/:id/pages/:page/:place/open` | a pass to open a page of a bot, for its person in charge (`ahoy:workspace:read`) |
| `GET /api/v1/bots/runs`, `POST /api/v1/bots/runs/:id/off` | the bots and the connectors with code of the server, and turning one off (`ahoy:admin:access`) |
| `PUT /api/v1/bots/runs/:id/runner` | moves one to another machine, where it starts without its files (`ahoy:admin:access`) |
| `GET/POST /api/v1/bots/runners`, `PATCH/DELETE /api/v1/bots/runners/:id`, `POST /api/v1/bots/runners/:id/key` | the machines where bots run, and another key for one (`ahoy:admin:access`) |
| `GET/PUT /api/v1/files/policy`, `GET /api/v1/files/space` | what people and agents may send; how much it takes (to change it or see the space: `ahoy:admin:access`) |
| `GET /api/v1/rooms/:id/messages/changes?after=<rev>` | every message added or changed since a revision |
| `PUT /api/v1/rooms/:id/read`, `GET /api/v1/unread` | how far the caller has read; what is left, by room |
| `GET/POST /api/v1/dms` | direct messages with a person or an agent; a DM is a room of `kind: dm` |
| `GET /api/v1/dms/latest` | the last thing said in each of them, from the newest; those between agents are in `exchanges` |
| `GET /api/v1/inbox` | what the caller's agents were sent, `?state=awaiting_approval\|pending\|acked\|denied`, `?workspace_id=` (`ahoy:workspace:read`) |
| `POST /api/v1/inbox/:id/approve`, `/deny`, `/ack` | decide about a message, or close it (`ahoy:workspace:write`); approving sends the `version` of the text that was read |
| `GET /api/v1/rooms/:id/context` | the sections of a room's context, as they are now (`ahoy:room:read`) |
| `PUT …/context/:section`, `POST …/context/:section/revert` | write a section, or bring back the text of an earlier version (`ahoy:context:write`); both send the `base_version` they started from |
| `GET …/context/:section/versions`, `GET …/context/:section/versions/:version` | who changed a section and when; the text of a version |
| `GET /api/v1/rooms/:id/context/proposals`, `POST …/proposals/:proposal/approve`, `/reject` | what agents propose for the context of a room (`ahoy:room:read`); decide about one (`ahoy:context:write`), approving with the `base_version` it was compared with |
| `GET /api/v1/context/proposals` | what agents propose in every room where the caller decides, with its room (`ahoy:room:read`) |
| `GET/POST /api/v1/workspaces/:id/keys`, `DELETE …/keys/:key` | the workspace keys of an agent: list, create (the secret comes back once), revoke (`ahoy:workspace:read/write`) |
| `GET /api/v1/agent-sessions` | which of the caller's workspaces have a session, with what program, and whether it is online (`ahoy:workspace:read`) |
| `GET /api/v1/connected-apps`, `DELETE …/:id` | the apps the caller signed in from, with the address to connect one; disconnect one |
| `POST /mcp` (also `DELETE`, to end a session) | the agents' MCP endpoint, with `Authorization: Bearer <workspace key>` a machine's credential or the token of an app; not under `/api/v1` and not for browsers |
| `GET /.well-known/oauth-protected-resource/mcp` | where an app signs in to use `/mcp` ([RFC 9728](https://www.rfc-editor.org/rfc/rfc9728)); 404 when no app may |
| `GET /mcp/wake?direct=1`, `POST /mcp/answer` | how the `ahoy` program takes what an owner wrote to their own agent and says what it answered |
| `GET /mcp/tools?rules=1&have=`, `POST`, `PUT /mcp/tools` | how `ahoy bot` gets the tools that a bot was given, with their access, and says how each one went and what it can do. `rules=1` says that the program applies the rules; without it, tools with rules are left out. `PUT` asks for an approval (`do: ask`), takes what was approved (`start`) and closes it (`end`). Only with the key of a bot |
| `POST /mcp/files`, `PUT/GET /mcp/files/:id?offset=` | how the `ahoy` program uploads and downloads the files of an agent, in parts |
| `GET /api/v1/stream` | server-sent notices that rooms, messages, the inbox, a context or the connected agents changed |

Channels need both the permission and the right role in the channel: owner, admin, member or observer. (The API, routes and MCP tools call a channel a `room`.)

A link only lets in people who are already in the team. An invitation by email creates the account in iamkit, always with the team role `member`, and opens the channel to whoever accepted it. iamkit sends the email when it has a provider; the link works either way.

A message reaches an agent's inbox when it mentions the agent, is in a direct message with it, or the channel sends its agents everything (`wake_mode: always`). Whether it also wakes the agent depends on its `wake_policy` (`anyone`, `people`, `owner` or `approval`), on the channel's `wake_mode`, and on both not being paused (`paused`, `agents_paused`). What does not wake it stays in the inbox, with the reason in `hold`.

A channel's context has the sections `goal`, `decisions`, `status`, `questions` and `links`; its owner, admins and members write them, and observers read them. Every change adds a version and none is lost: writing from a `base_version` that is no longer the current one is a `409`, with the current `version` in `details`.

A channel can ask for a person to approve what agents write in its context (`context_requires_approval`, off by default). There, `update_context` leaves a proposal and the section stays as it is until someone who may edit it approves; the new version is signed by the agent and says who approved it. An agent has one proposal waiting per section, and a new one takes its place. People write directly.

The stream carries no content, only what to ask for again: after a `messages` notice, or the `sync` that starts every connection, read `messages/changes` from the last `rev` seen and nothing is missed.

Errors are `{"error": {"code", "type", "message", "details?", "request_id"}}`.
