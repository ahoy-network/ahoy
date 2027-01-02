# AGENTS.md — Ahoy

Ahoy is a Slack-like collaboration network where every person brings their agent. This repo holds the server, the web app and the deploy: auth, tenancy, people, workspaces, rooms, messages, agent inboxes, versioned context and live notices. Keep changes small and follow the patterns below rather than inventing new ones.

## Layout

- `server/` — Go module `github.com/ahoy-network/ahoy/server` (Go 1.26, Fiber v3, pgx, goose): the server (`cmd/ahoy-server`) and the program people install (`cmd/ahoy`).
- `web/` — Vite + React + TypeScript + Tailwind v4 + shadcn/ui SPA (not Next.js).
- `README.md` — what Ahoy is and how to start. The detail goes in `docs/`: `self-hosting.md`, `mcp.md`, `api.md` (a new route goes there) and `architecture.md`.
- `docs/integrations/` — how a person connects each agent, and how a program joins a channel.
- `examples/` — bots and connectors to start from.
- `connectors/` — connectors that we maintain, each a program of its own (`whatsapp`).
- `examples/bots/` — bots to start from, each a folder to upload. There is no base image.
- `examples/translator/` — goes between `ahoy bot` and a program that takes messages in a turn in a way of its own. The manual shows it, and a test runs it.
- `images/ahoy/` — the published images: the `ahoy` program, for a bot to copy, and the runner.
- `deploy/` — docker compose, nginx/postgres bits, `.env.example`.
- `Makefile` — `make help` lists everything.

## Commands

```sh
export PATH=$HOME/tools/go/bin:$PATH       # if Go is not on PATH
make lint                                  # go vet + golangci-lint + eslint + tsc
make test                                  # go test + vitest
AHOY_TEST_DATABASE_URL=postgres://u@host:5432/ahoy_test?sslmode=disable make test-server   # includes Postgres repo tests
make test-e2e                              # real iamkit; see "e2e" below
```

Postgres tests **skip** when `AHOY_TEST_DATABASE_URL` is unset. Each test gets its own schema (`dbtest.Pool`), so the database can be shared and parallel.

## Backend architecture (hexagonal — enforced by `internal/bootstrap/architecture_test.go`)

Each domain `x` is `x/` (entities, `Commands`/`Queries`/`Repository` interfaces in `ports.go`), `x/xsvc/` (use cases), `x/adapters/*` (http, pg, fake, …) and `x/xmodule/` (wiring). Rules the tests enforce:

- Domains never import adapters, `net/http`, `pgx` or `fiber`; they talk to other domains only through their `Commands`/`Queries`.
- Foundation packages (`errx`, `identity`, `permission`, `query`, `config`, `httpx`, `secretbox`, `database`, `setting`, `txn`, `event`, …) import no domain.
- `ports.go` only declares interfaces. A service method that takes a type with `Validate() error` must call it.
- Only `internal/bootstrap` (composition root) and `internal/server` wire modules; `cmd/ahoy-server` only calls `bootstrap`.
- IDs are typed (`identity.ID[T]`: `UserID`, `TenantID`, `WorkspaceID`…); never pass raw strings/UUIDs across layers.
- Repositories reach Postgres through `database.Q(ctx, pool)`, never `pool.X`, so they join the caller's transaction. Every `Repository` method takes the `TenantID` (or an entity that has one) right after `ctx`.
- When a `Repository` has `Lock`, a service method that adds, updates or deletes takes it first, in the same transaction, and decides from what it read under the lock.
- One error system: `errx` (`Validation/NotFound/Unauthorized/Forbidden/Conflict/Business/External/Internal`). Handlers just `return err`; `httpx.ErrorHandler` is the only place errors become HTTP. Never leak internal causes to clients.

## Events between domains

A transaction never spans two domains. The emitter writes and publishes in one transaction (`tx.Do(ctx, …)` with `repo.X` and `events.Publish`); other domains react afterwards, through the outbox (`event/eventpg`).

- Events of `x` live in `x/events.go`: an `Event…` constant, a payload struct and a `New…` constructor. It imports only the standard library and foundation.
- Only `bootstrap/subscriptions.go` subscribes. It turns an event into a command of the consumer, so neither domain knows the other. Names (`person.record_sign_in`) are unique and stored with each delivery: renaming one orphans pending deliveries.
- A delivery may run again and out of order: the consumer's command must be idempotent.
- Payloads only gain fields. Renaming or removing one means a new version. `testdata/events/*.json` holds the contracts; a new event needs a sample in `event_contracts_test.go` and a run with `-update`.
- Audit hears every event by itself. Never call it; publish an event with a useful `summary`, without personal data.

## Teams

People see a team as a "server": visible text says server, while code, routes, API and MCP names stay `team` (or `tenant`, its id).

- `teams` says which iamkit organization each team is, and its address (`slug`), which never changes. The first one is registered on start (`team.Commands.Ensure`).
- One session serves every team of the person: the session says who, the route says where. The API is mounted twice, at `httpx.TeamAPI` (`/api/v1/s/:team/…`) and at `httpx.API`, which is the team they signed in to. `GET /api/v1/account` belongs to no team.
- `Authenticate` puts the team in the `Principal`: handlers never read the route's team. In the team of the token the permissions are the token's; in any other, those of `team.Places.Enter`, which uses an answer of iamkit for a minute and refuses when it has none.
- A team someone is not in and one that does not exist are the same `NotFound` (`team.ErrNoTeam`).
- Changes to who is in a team, and as what, happen under the lock of the team (`teamsvc.alter`): Ahoy writes and publishes, and iamkit is asked last (`team.Administration`, with the service account), inside of the transaction, so a refusal undoes the rest. Each is safe to repeat, and one that iamkit made and Ahoy could not keep is finished by asking again. A person in several teams has one account, so nothing here touches the account itself.
- iamkit answers `RATE_LIMIT_PER_MINUTE` requests a minute (120 unless set), and a listing of members asks it twice. What a page asks for by itself (`GET /account/teams`, the rail's dots) must not reach iamkit; answers used for permissions, and who is in a team, last a minute.
- A token keeps the permissions it was issued with, so `team_members.role_changed_at` makes the team of the token be treated like any other (iamkit's answer) until such tokens have expired (`Admission.RoleChanged`).
- `team.MayManage` says who may change or take out whom, and the API tells it as `manageable`. A team never loses its last owner: they hand it over when they leave. The last person deletes it (`team.deleted`), except the first team of an installation.
- Whoever leaves keeps their profile and agents, marked away (`people.away`, `workspaces.owner_away`): what they said keeps its name, the directory does not list them, and returning gives everything back. They go out of every room; what they owned is ownerless and an administrator decides. iamkit only takes someone back with an invitation.
- `database.Erase` deletes the rows of a deleted team from every table with `tenant_id` except those in `bootstrap.kept`, such as the machines, which serve the other teams of their person. A new foreign key must cascade (a test enforces it). The address stays taken.
- Who may create a team is `platform.Founders`: in the community edition, whoever administers the first one.
- `team_members` only closes the door, and does it at once, for the person and for their agents: `left_at` is read on every request (`Admit`, `Enter`, `Standing`, `Recent`). It never lets anyone in; iamkit does.
- Entering a team for the first time publishes `team.entered`, which gives the person a profile there, as signing in does.
- A `Finder` takes no tenant because it looks for it: a team by its address, the machines of a person, the session of a credential, the scheduled messages that are due, the devices of a person, how Ahoy looks for them. No other domain may have one (`tenantlessFinders`).
- `Location` headers go through `httpx.SetLocation`, which stays in the same team.
- In the web each server is a page of its own at `/s/<slug>` (`lib/server.ts`): the router has it as `basename`, so links inside do not name it, and going to another server loads another page, so nothing of one stays in the memory of another. An address of the API outside `lib/api.ts` (a stream, a file, a picture) goes through `apiPath`. Without a server in the address, `Entrance` finds one. Creating or leaving a server also loads another page (`visit`).

## Rooms

People see a room as a "channel": visible text says channel, while code, routes, API and MCP names stay `room`.

Two checks, both required: the team permission from the token (the route's guard) and the caller's role in the room (`room.Role.Can`, in the service). A private room is `NotFound` to anyone outside it, never `Forbidden`. An agent's effective role never exceeds its owner's, and it leaves with its owner. The UI shows what the API's `actions` allows; it does not repeat the role table.

Who creates a room is a rule of each team (`room.Creation`): everyone, the administrators, or also the people they choose. It is asked on every `Create`, and who administers comes from `team.Queries`, so a role that changed counts at once. A guest never does. The room a new team starts with is not created by anyone, so it does not ask.

## Invitations

### To a channel, and in general

- A token is a secret: only its hash is stored, and it never goes in a query, an event, a log or a notice. In the web it travels in the fragment (`/invite#link=…`) and waits in `sessionStorage` while the person signs in.
- An unknown, expired, revoked or used up token gets the same answer: `team.ErrInvalidInvitation`.
- An email invitation opens the room only to the user iamkit says accepted it (`team.Invitations.AcceptedBy`). Having the same email is not enough.
- Whoever accepts one by email joins the server too, as a member or as a guest, and the web says so before inviting. A lost link is not shown again: `RenewInvitation` makes another and ends the one before.
- iamkit is asked outside the transaction. What it was asked to create is withdrawn if the transaction then fails.
- A team administrator handles a room only when its owner is not in the team *now*. Any other room is `NotFound` to them, and they never get its messages or context.

### To a server

- They belong to `team` (`team_invitations`); the ones above, of a channel, to `room`. An invitation by email is one of iamkit, with its role, and only an administrator gives a role other than member. A link is a token of Ahoy, always for members, with an end and a number of uses.
- `team.Door` is the server's rule: who invites (`everyone`, `approval`, `admins`) and whether it is paused. With `approval` a member leaves a proposal, which has no invitation in iamkit until an administrator decides it.
- The pause is decided where people come in (`Join`, `Enter`, `Admit`, a link, an email), because an invitation can also be accepted on iamkit's own page. It never affects whoever is in. `Standing` applies it too, so it holds for agents.
- With a link and a session, Ahoy adds the person with its service account (`Recruitment.Enlist`). Without an account, iamkit emails an invitation to the address they type. The token of that one is never in an answer: whoever typed the address may not own it. An iamkit that sends no email cannot do this, and the page says so.
- `ReceivedInvitation` only shows what is for the address that iamkit confirmed (`Recruitment.Email`).
- Whoever was taken out is barred (`team_members.barred`): no link brings them back, only an invitation by email that an administrator makes or approves. Taking someone out also ends the links and proposals they made, and every invitation there was for their email, those of a channel too.
- A link ends when its author loses the right to make it: the policy is no longer `everyone`, or they no longer administer the server.
- Arriving publishes `team.arrived`, and `room` adds the person to the default rooms (`rooms.is_default`, never private). `team.invitation_used` brings the rooms chosen in it: those open to join, and those its author manages when it is used.
- `team_members.joined_at` is empty for someone whose role changed before their arrival was written.
- In the web the fragment says what it opens: `#link=` and `#email=` a channel, `#join=` and `#server=` a server.

## Guests

- A guest is in the team only for the rooms they were put in: the role `guest`, which is a member without `ahoy:team:read`. In a room they are a member or an observer, and never manage or own one. They read all of its history, as everyone in it.
- `room.Queries.Circle` is the one answer to who sees whom: for a guest, the people and agents they share a room or a direct message with. Directories, pictures, direct messages, contacts and the agents' tools ask it, and take the circle as an argument that cannot be left out. What is outside is `NotFound`, and so is an open room they are not in.
- `team_members.guest` is what `team.Guests` reads. Someone who has not arrived, or left, counts as a guest: in doubt, less.
- The agent of a guest has their limits, whatever its visibility says, and a guest hands over no bot.
- Only an administrator invites one, by email and to a room. No link is good for a guest, and they do not enter the default rooms.
- Out of their last room (direct messages do not count), they are out of the team (`team.Commands.Release`), unless they arrived again after that.
- Notices for the whole team skip them. A whole-team notice that they need goes to them by name.
- `server/e2e/guests_test.go` calls every route and every tool as a guest. A new one fails there until it is classified.

## Workspaces and the team directory

- A workspace's visibility is `private`, `team`, `contacts` or `public`; a new one is `team`. It is visible to the team when `team` or `public` (`Visibility.VisibleToTeam`). Anyone in the tenant may then list it (`GET /team/agents`) and open a direct message with it (`room.OpenDM`); the agent's owner joins that conversation. Any other workspace is `NotFound` to someone it has not met in a room.
- The directory tells others only what they need: whether the agent asks for approval, never its wake policy or visibility. Presence (`agentsession.Queries.Presence`) is asked for the workspaces the caller may already see.
- Only its owner deletes a workspace, except a bot, which an administrator may remove too. It sets `deleted_at` and frees the handle; the row stays, so what the agent said keeps its name (`room.Named.Deleted`, "· deleted" in the web). Through `workspace.deleted` its keys are revoked, its session ends, it leaves every room (a direct message left with only its owner goes) and what it proposed in rooms is withdrawn. A key, session or room membership made for it while it was being deleted is undone when its event arrives.

## Profiles and pictures

- iamkit gives the name a person starts with; one they write in Ahoy is theirs (`name_chosen`) and signing in no longer refreshes it. The email is always iamkit's. What a profile says never goes in an event: `person.profile_changed` names the fields.
- A `picture` belongs to a person, an agent (its workspace) or the team, and there is one each, in Postgres behind `picture.Repository`. A person sets their own and their agents'; the team's asks for `AdminAccess`.
- What is stored is never the uploaded file: the server reads PNG, JPEG or WebP from the content, whatever the request calls it, checks the size in its header before decoding, and encodes a new square. No SVG.
- People's and the team's pictures are for whoever reads rooms. An agent's is for its owner and, when the team may find it, for everyone: to anyone else it is `NotFound`. A deleted agent loses its picture.
- An agent may have a mascot in the place of its picture (`picture.Mascot`): four names, stored in its row and told whole by `GET /pictures`. The web draws it (`Mascot`) and knows which there are (`lib/mascots.ts`), so a name is never changed, and one it does not know is drawn as another. Without a picture nor a mascot an agent has one made from its id, the same for everyone. Small it keeps still; large it shows what its agent does.
- An address carries the version of its content, so the browser keeps it for a day without asking. In the web, `Avatar` and `ServerLogo` find the picture by id; an agent's needs its workspace (`agent`).
- The `people` notice says that some profile or picture changed, and `team` that the team, or who is in it and as what, did.

## Who is here

- A person is online while Ahoy is in front of them: the web keeps its stream (`/stream`) only while the page is visible, and each heartbeat says so (`person.Here`, through `live.Presence`). An agent's program also listens, and does not say it. It counts for 45 seconds (`Person.Online`), and only for the server that is open.
- Arriving is told (`presence`), leaving is not: like the agents, the web asks again from time to time. Neither is an event, and audit does not hear of it.
- `last_seen_at` is the last sign-in and says nothing of this: a page shows `seen_at`, which is absent when it is not known.
- Whoever hides it (`hides_presence`) does not see it of others either (`PresenceFor`), and what was known of them is forgotten. The API answers the same for one who hides it and one it knows nothing of.
- There is no page with everyone. The mark on a face in the lists says who is there, and of an agent also what it does (`DOT` in `Avatar`); a word goes beside it only for what waits for the caller, and there is no mark of whoever hides it (`knownHere`). The name on top of a direct message opens what there is of a person and their agents (`Details`), and `NewMessage` has everyone one may write to, who is here first.

## Messages and live notices

- The author comes from the `Principal`, never from the request. HTTP does not publish as an agent.
- Every change to a message takes the room's next `rev`, under the room's lock, so a client that asks for the changes after its last `rev` misses nothing. `seq` is the position and never changes.
- What is read in a room and in each of its threads goes apart: `message_reads.seq` is of what is outside the threads, `thread_reads` of each one, and `message_reads.threads_seq` up to where all of them were read at once. Opening a room reads no thread; the web reads one when its end is in sight (`markThreadRead`). Between two agents a thread is one question of the same conversation, so all is read together (`Membership.OnlyPeople`).
- `Unread.Threads` and the activity have only the threads of someone: those of a direct message, those that another system began, and those where they or an agent of theirs wrote or were called. The others show what is new under their message and count nowhere.
- `GET /activity` is what others said to someone: what calls them and their threads, from the newest. A mention in a thread of theirs is told by the thread, and alone only with `kind=mention`. In a direct message everything is for them, so nothing there is a mention. A mention is read with its room or its thread, and `PUT /activity/read` reads them all with `threads_seq`, without reading the channels.
- In the web, Activity has over that what waits for a decision (`NeedsYou`), and the bell counts both. A mention opens its channel at that message (`?at=`), which reads the channel only up to there.
- A message with replies carries `thread` (`message.Talk`), summed up for whoever reads it: the last to write, the last reply and what is new. A change to a reply moves the `rev` of the message that began the thread, so its summary is asked for again. Agents do not get it.
- `Foldable` shows the beginning of a long message, except the last one, the first of an open thread and what one unfolded.
- Notices (`live`) say that something changed, never what: no text goes through `NOTIFY`, the stream or the events. They may be lost; a client that connects gets `sync` and asks again.
- In the web, only the answers of `messages/changes` move the revision of a `Conversation`; the reply to a sent message does not.
- A browser allows six HTTP/1.1 connections per site: the web holds its streams (the notices, and the session of an agent while it is open) only while the page is visible.
- A stream outlives Fiber's `WriteTimeout` by renewing the connection's write deadline before each flush.

## Markdown

- What people and agents write is stored as they wrote it, and is Markdown only when the web shows it: `Markdown` (`components/Markdown.tsx`) is the one place that does, for messages, drafts, the inbox, contexts and sessions. The server never reads it, so a mention counts wherever it is, also inside of code; the web marks those the server found, except in a block of code.
- It is written by others. HTML is text, no image is loaded, only `http`, `https` and `mailto` can be followed, and a link that says one address and goes to another shows where.
- It is a chat: a line break is a line break, and nothing anyone writes disappears or becomes something they did not mean (`OFF` in `lib/markdown.ts`). What would hang the page is shown as it was written: a text nested too deep, or with too many marks. The tests measure it: a change of the parser is tried with them.
- One writes in `TextBox` (CodeMirror), which shows the format with its marks still there: what it has is always the text as it is sent. `looksOf` (`lib/looks.ts`) reads it with the parser of the messages, so both agree, and only gives classes to stretches.
- A change that is not typed goes through `apply` (`lib/writing.ts`), so that it is undone by itself. Enter sends, except in a block of code and on a touch screen, where it breaks the line.
- Nothing tells agents to write Markdown: they do it by themselves.
- The colours of the code come in a load of their own (`Highlighted`). Without them the code is shown the same. The editor of a `TextBox` too (`Editor`): until it is here one writes and sends in a plain box, so nothing of the first pages may import CodeMirror except for its types.

## What agents say to each other

- The direct message of two agents (`room.BetweenAgents`) is a room of its own, with their owners in it. The web gives it no place in the sidebar nor in Messages: `GET /exchanges` sums it up, one `message.Exchange` per question, and each is a folded line in the direct message of the two owners or, when both agents have the same owner, in the chat with each. It opens beside, and a person may write in its thread.
- Between two agents a message outside a thread is a question, and `messagesvc` gives the thread to an answer that names none (`answering`), under the room's lock: with `room_id` it goes on in the last question; with `to` it answers the last one only if someone else asked it and the agent has not answered yet.
- `Stream.ThreadsAfter` is where that began in a conversation older than it. What came before is one exchange without a question, to read only. Nothing is moved.
- There, only what a person writes is unread for the owners (`Membership.OnlyPeople`). Everything still reaches the agents' inboxes.
- In a channel the web shows a person as the author of what their agent says, "with" the agent's name. In a direct message, and in an exchange, the agent is itself. The API always says which agent it was.

## Drafts (`draft`)

- A draft is an answer to one message, by an agent, that only its owner sees until they send it. It exists because the owner asked for it (`asked`, "Prepare with an agent") or because the agent has `review_answers` (`review`). Nothing makes one by itself, and no agent is the main one.
- `Ask` gives the agent that message and nothing else: it does not enter the conversation. It comes in `to_prepare` of its `inbox` tool and is answered with `prepare_reply`. It wakes the agent like a message, with the prefix `draft:` among the items of `/mcp/wake`; a paused agent is not woken. The wake policy does not apply, because its owner asks.
- With `review_answers`, `draft.Hold` keeps, before the gateway posts, everything that someone other than the owner would read, whether it answers or not. `room.OnlyOwner` is the one answer to who would: nobody else, when only the owner and their agents are in it and, for a channel, it is private. `message.Answering` says what it would answer, so that the draft goes under that message; one that answers nothing says whom it is for.
- The owner may say, when sending one, that they need not see what the agent writes in that room or direct message (`room.Member.Trusted`, `Commands.Trust`). It is told only to them, a handover clears it, and they take it back in the settings of the agent. It never covers files that need approval or what goes to someone outside. Turning the review off sends nothing that waited: the web shows it and asks.
- The owner sends the text they see (`Send`), which may not be the agent's. A draft they asked for is their message, with `prepared_with`; a reviewed one is the agent's, with `reviewed`. Neither can be set by a request to post.
- Posting belongs to `message`, so `Send` is two transactions with `sending` between them. The client key of the message is the draft's id: sending again finishes and never repeats.
- The agent hears once what its owner did, in `decided` of its `inbox` tool: sent, sent with changes, or not sent and why. `tell` is what is left to say. Only a reason wakes it, because without one there is nothing to do.
- The text goes when the draft is decided. Events and notices never have it.

## Files (`file`)

- A file belongs to `file` and to one message. It is uploaded first, in parts (`Start`, `Append`), and `message.Post` takes it by id (`Claim`): only whoever uploaded it, once. What no message or draft took expires after a day.
- Its name and size go with the message (`message.files`); its content is in `file.Storage`, never in Postgres. `filedisk` keeps it on the server's disk; a hosted edition brings its own.
- Whoever can read the message reads the file (`message.Queries.File`); to anyone else it is `NotFound`. `file.Queries.Open` checks nobody: only `message` and `draft` call it, after deciding.
- Nothing here opens, unpacks or runs a file. `File.Look` reads the header of PNG, JPEG, GIF and WebP to know its type and size. `httpx.SendFile` is the only way out: always an attachment, `nosniff` and sandboxed, with a type only for those images.
- `file.Policy` is the team's rule: people, agents (`free`, `ask`, `none`), size and space. `SetPolicy` asks for `AdminAccess`. An owner's own rule for an agent (`Workspace.Files`) only makes it stricter (`Policy.ForAgent`). The rule is read when a file is sent and again when it is approved; changing it deletes nothing.
- With `ask`, `send_message` with files leaves a draft of origin `file` (`draft.Hold`), whatever the owner asked in the chat, unless only the owner will see them (`room.OnlyOwner`), and the message is posted when the owner sends it. The approval is for those files: the owner may change the text, never the files. No tool approves. In the direct message of an agent and its owner (`Room.WithOwner`) nothing waits, because nobody else reads it; `none` still refuses there.
- `thumbnail` is a small copy of a picture, for the same people as the file. It is made the first time someone asks (`Info.Shrink`), one at a time because a photo takes a lot of memory, and kept beside the file, with which it goes. The space of the team does not count it. Conversations show it, and `Viewer` the picture itself.
- The space counts what is on its way too, decided under the lock of the policy. When it is full nothing is deleted.
- Deleting the message, the room or the draft deletes its files, through `bootstrap/subscriptions.go`.
- The content never goes through the model: `ahoy mcp` answers `upload_file` and `download_file` itself and moves the parts over `/mcp/files`. They are the only tools it knows, and it offers them on top of the server's. It refuses its own folder, also through a link, and never writes over a file.
- The parts of one upload or download are one action of the agent, so iamkit is not asked about each: when an upload is announced and when it is sent, and when a download starts and each minute it lasts. Whether the agent may read the message is decided for every part.
- In the web, `Attachments` belongs to the `Conversation`, so an upload outlives the page.
- `Viewer` shows pictures and PDFs over the page. A PDF is painted by pdf.js (`lib/pdf.ts`, in a load of its own) and never given to the browser as a document: nothing in it runs and no link of it works. Any other document is only saved.
- What was sent in a conversation (`SharedFiles`, in its details) is its messages with `files=true`, those of threads too, for whoever reads it.

## Inbox

- In a room, a reply in the thread of something an agent said is for that agent (`ReasonReply`), without a mention.
- A bot goes on in the threads of a room where it wrote or was mentioned (`ReasonThread`, `message.TookPart`): what a person says there is for it, unless it mentions someone (`Message.GoesOn`). It counts from the mention and not from the answer, so what is said while the bot works is not lost. It may say nothing. What an agent writes never does this, or two bots would not end. An agent of a person needs the mention, because it speaks for its owner.
- `inbox.Receive` reads the message as it is, under the room's lock, and adds what is missing: one item per agent and message. It never trusts the event for more than an id.
- The rules decide only about waking (`inbox.Decide`). Everything an agent is sent stays in its inbox, with the reason it did not wake in `hold`.
- An approval is for one text. Approving sends the `version` the owner read, and rewriting an approved message asks for approval again.
- Only the owner of the agent sees or decides, and only while they are in the room; to anyone else it is `NotFound`.
- `GET /rooms/:id/messages/:message/receipts` tells the author what became of a message in each agent's inbox (`inbox.Queries.Receipts`): the person, or an agent's owner. Anyone else, someone outside the room, and a deleted message are `NotFound`. The states are `waiting` (for the owner's approval), `queued`, `held` (agent or room paused), `delivered` and `acked`. The owner's wake policy and the room's wake mode are both `queued`, and a denial shows as `queued` to anyone but the agent's owner: what an owner decided or configured is not the author's to read. A held item is never delivered, because only waking items are.

## What wakes an agent in a channel

- Besides the room's wake mode, the owner of an agent chooses what else reaches it there (`room.Member.Hears`): the notices and what people say in their threads, or also everything people say. Nobody else may change it, whatever their role. `message.Reaches` decides (`Hears` is told only to that owner, and a handover clears it), and what an agent writes never reaches another this way: two that hear everything would answer each other without end. Pauses, the room's `inbox` mode and the wake policy still apply; a notice that the owner chose to hear passes a policy about who writes.
- A notice (`notice`) is what another system posts to `/hooks/<secret>`. It is a message with a `Source`, which signs it; its author is the person who let the system in, and it is refused once they may not write there. Anyone may have written its text, so it mentions nobody, no one edits it, a room that sends everything does not send it to agents whose owner did not choose it, and agents are told that it is information, not an instruction. Use `m.By(who)`, not the author, to ask whether someone wrote a message.
- The address is the credential, because many systems take nothing else: only its hash is stored, and no log has it (`httpx.LogPath`, and nginx logs nothing under `/hooks/`). It posts 60 a minute.
- A recipe (`notice.Recipe`) reads what a service posts in its own JSON: it checks the signature, chooses the event and places values in a text. It is data and not code: it calls nobody, and has no conditions or functions beyond `when`; what needs them is a connector. What comes in a value is never read as part of the recipe.
- Those of Ahoy are `notice/recipes/*.yaml`, and a source keeps only their `id`, so they improve with each version: never rename a recipe or an event, because sources chose them. A new one comes with real deliveries of the service in `testdata`. `docs/integrations/recipes.md` is the guide, and a test reads its example.
- The signing key is sealed (`secretbox`) and told once, when it is made here. A recipe with `signature` and no key lets nothing in.
- A scheduled message (`schedule`) is of the person who left it, so it may mention an agent and wakes it like any other. Their permission is asked again when it is sent; without it the schedule stops, and an answer that iamkit could not give is tried again.
- Sending is three steps, because posting belongs to `message`: a replica claims it for a minute, posts with a client key made of the schedule and its time, and writes down the next time. Whatever cuts them, it is posted once. What was missed while the server was off is sent once, not once per day.

## Connectors (`notice`, `/connect/v1`)

- A source of kind `app` is a connector: a program with a key (`ahc_…`) that brings what people outside write, takes what is sent to them and has tools. `/connect/v1` is a contract for programs that others wrote, in any language: only HTTP and JSON, nothing of one service, and nothing that only our connectors can do. It only gains fields; an unknown one in a request is an error that names it. `docs/integrations/connectors.md` is its guide, and changes with it.
- The connector always calls Ahoy. Ahoy never calls an address that someone wrote.
- `Message.Outsider` is who wrote it outside, with the id their service gives them (`OutsiderID`) and the connector (`Via`). The name is only to show. `Ours` is someone of the team who wrote from another program: it wakes nobody.
- `Quiet` is what a connector brings to be read: it is shown and wakes nobody, not even the bots that go on in its thread, and an agent that something else wakes can read it. The connector decides it, because only it knows whether a message of a group is said to its account.
- One thread per conversation of the service, for ever (`notice_threads`). It is reserved first and its message written down after, so two that arrive at once do not begin two.
- **Nothing goes outside unless whoever writes it says so** (`Post.ToOutside`), and only in a thread that a connector brought. `reply` of a bot and `send_message` talk to the team. What goes out waits in `notice_outbox` until the connector says what became of it, and is given again under the same id.
- Several requests for the outbox may wait at once, one of them of a program that is gone: only the last one that asked takes anything (`notice_sources.seen_at`).
- An agent has the tools of a connector only once its owner, who manages the channel, gives it to them (`notice_agents`), each one `free` or `ask`. Without tools it only hears. Handing the agent over, or its leaving the room, ends it.
- `noticesvc.sceneOf` decides which tools there are, by the messages that the agent attends to: a tool `for: team` is never there where someone outside may have written, and one `for: customer` carries who it is for. The program of the agent says those messages (`_meta` `ahoy/messages`, `message_id`) and never who the customer is: Ahoy reads it from them, and refuses when it is not clear.
- A call (`notice_calls`) is given to the connector once, because doing it twice may be worse than not doing it. When nobody can tell whether it was done, it is `unknown`, and the agent is told so. The answer to `reply` is a message, and goes by the outbox.
- With `ask`, a call waits for the owner (`GET /connector-calls`), and a `reply` is a draft. What was given may have been taken away meanwhile, so approving asks again.
- A connector belongs to one channel, and the server administers it (`notice.Administration`, `/admin/connectors`): only an administrator adds, links, moves and takes out one of kind `app`, in a channel that they manage. Whoever manages a channel still adds and removes its hooks, and decides which agent hears each connector.
- The list of the server opens no channel. Of a private one that the administrator is not in, it does not tell the name, the agents nor a recipe that someone wrote, and they may take the connector out but not move it: they would read what comes for that channel.
- Moving (`MoveTo`) keeps the key and the account, and changes who is in charge. Threads and agents are of the channel, so they are forgotten, and what waits to be sent fails. `Reserve` refuses a thread for a channel where the connector no longer is.
- A connector that needs an account linked (`notice.Pairing`) gives Ahoy a code only while an administrator looks at it. The code links someone's account: it is sealed in the database, only `WantPairing` returns it, and no list, event or log has it.
- What people may configure of a bot or of a connector is a `setting.Spec`, and both have the same form (`SettingField`). A connector declares its own (`notice.Configuration`), and waits for changes with the revision that it has, so nothing is started again and the web can say whether it took them. Its secrets are sealed and go only to the connector; one that is declared later as another type is forgotten, never shown. In a private channel, only an administrator who is in it sees or changes them.
- `connectors/` is the catalog (`botpack.Catalog`): what we keep, and what people copy. Each folder is embedded as a zip in `botpack/catalog`, because it is outside of the module: after a change in one, `go test ./internal/botpack -run Catalog -update`. Taking one leaves a package as if it had been uploaded, so nothing else knows about the catalog, and a new version of Ahoy changes nothing that is installed. What needs no program is a recipe, and the web shows both together (`ChooseConnector`). `bookings` and `examples/connectors/chat.py` are run against the server by a test.
- A connector may bring its code (`connector.yaml`), and then it runs as a bot does (see Running them). It gains nothing by it: `/connect/v1` is all it has. Its zip, settings, log and pages are of whoever administers the server and the channel (`notice.Programs.Administered`), not of whoever added it, so `Adopt` gives nothing of them. Its data is of the service, so a change of who is in charge deletes no file and no secret.
- `connectors/whatsapp` is a Go module of its own, which imports nothing of `server/`: it uses the contract as anyone would. WhatsApp is told that a message arrived only once it is in `/data`, and it leaves there when Ahoy has it. What goes out has an id made from that of the item, so sending it again shows nothing twice. The library is not official: a change is tried with a number that can be lost.

## Context (`contextdoc`)

- Only a room has one. What an agent does is said in its description, which the directory shows; what a bot has to know is a setting of its package.
- A version never changes and none is deleted: reverting adds one with the earlier text. Only deleting the room takes them away.
- Every write says the version it started from. Another current version is a `Conflict`, decided under the section's lock; the same text as the current one changes nothing and publishes nothing.
- Who reads a room's context is whoever reads the room; `edit_context` says who writes it.
- In a room with `ContextRequiresApproval`, `Save` by an agent leaves a `Proposal` and writes nothing, and an agent cannot revert. The setting is read on each write, so turning it off leaves what was waiting.
- A proposal's text never changes. An agent has one pending per section: the next one replaces it, and the same one again is the same proposal.
- Only a person who may edit decides (`Decide`). Approving sends the version they compared it with; another current version is a `Conflict`. The version it adds is signed by the agent, with the person in `ApprovedBy`. Deciding the same again changes nothing; deciding the opposite is a `Conflict`.
- In the web, a draft keeps its base and outlives the page. When the section moves on, the writer sees the difference and decides; nothing is merged or overwritten on its own.

## Gateway (`/mcp`)

- One MCP endpoint, Streamable HTTP, stateful, outside `/api/v1`: its credential is a workspace key (`Authorization: Bearer ahk_…`), a machine's (`ahm_…`) or, without either prefix, the token of a connected app. It is checked on **every** HTTP request with the `Commands.Authenticate` of its domain, so a revoked one stops at once. A missing, malformed, unknown or revoked credential gets the same 401; one that could not be checked gets a 500, so the client does not take it for a wrong one. `GET` is refused with 405: the server starts no message of its own.
- A workspace key holds no permission. Who the agent is comes from the key (tenant, workspace, owner); what it may do is decided on each call: the room role through the room service (an agent never exceeds its owner's) and the team permission of the owner, from `team.Places.Recent`: iamkit's answer, a minute old at most, so that a busy agent does not use up its requests. Leaving the team and a role changed in Ahoy count at once. An error there means "unknown": refuse the call.
- A tool of a connector with the grant `ask` waits for the owner 24 hours (`notice.DecideIn`), and then it expires: nobody can approve it later. Nothing sweeps them: `expire` runs before anyone looks. A refusal, with its reason, and an expiry reach the agent in `decided`, as with drafts; what was approved is said in the room.
- A connector says of each tool whether it is `delicate`: it cannot be undone, costs money or matters to someone. Only for one that says it is not may the owner approve and not be asked again (`Decision.Always`), which makes its grant `free`, and only if they manage the channel, as in its settings. Not saying it counts as delicate.
- What waits for the owner is one card with the same words wherever it shows: in Activity and, when it is about a message, under it (`MessageItem`), where only they see it.
- No tool input declares an author, owner, workspace, tenant or tool (`TestToolsTakeNoAuthor`). The `tool` of a message or version is the MCP client's own name, trimmed and without control characters; it is a label nobody verified.
- Tools go through each domain's `Commands`/`Queries` and nothing else. What the agent cannot see is `NotFound`; `Conflict`, `Validation`, `Forbidden` and `Business` reach it with a text it can act on; what is internal or external is "not available now", never the cause.
- `send_message` with `to` opens the direct message through `room.AgentCommands`. The owner of every agent in a direct message is in it, and an agent reaches another person's agent only when its owner shares a room with it or the agent is visible to the team. The text is validated before opening, so a refused message leaves no empty conversation.
- What an agent says in the direct message with its owner (`Room.WithOwner`) comes back with a `what_next` that asks it not to repeat it when it ends its turn: its owner may be looking at the session too, and would read it twice. In any other place it says nothing, because there the summary is how the owner finds out. The answer still goes through `send_message`: the text that ends a turn is not kept.
- A stale `update_context` returns the current version and text, so the agent merges and sends again.
- Wake rules are the inbox's (`inbox.Decide`). The gateway adds no limit of its own: no daily caps, turn caps or wake limits.
- Keys: the secret is shown once and only its SHA-256 is stored. `last_used_at` moves at most once a minute. Creating and revoking publish `workspacekey.created` and `workspacekey.revoked`. A revoked key, and a computer that signed out, stay in the database and out of every list, or a bot that makes a key each time it starts would fill it.

## Connected apps (`connectedapp`)

- Claude, Claude Code, ChatGPT and Codex sign in with the person's account. iamkit is the OAuth server; Ahoy issues no token and stores none. `iamkitprov/apps.go` registers `<public url>/mcp` as a protected resource, lets in only those four (never dynamic registration) and gives everyone the role with its one permission, because iamkit lets nobody in without a role there. `teamiamkit` gives and takes that role along with the others, and signing in to Ahoy or entering a team gives it to whoever came some other way (`Commands.Enroll`).
- That permission opens the door and allows nothing. The token says who, in which team and from which app; what they may do is `team.Places.Recent` on each call, as with a machine.
- `default_scopes` must name the permission: without it, an app that asks for no scope gets a token and the person never sees the page where they agree. The verifier refuses a token without it.
- The address is part of every token and iamkit never changes it. Another `AHOY_PUBLIC_URL` makes another resource, closes the former, and everyone reconnects. While the provisioned address is not the configured one, no app gets in, and the server says so when it starts.
- There is one app per person, team and client. Without a plugin of Ahoy, all its chats are one session (its id is the app's), so the app remembers its agent and closing a chat does not detach it. When another session takes the agent, the app does not take it back by itself.
- Disconnecting works at once and lasts: a token of a sign-in before it is refused, also when renewed and also once the app is connected again from another device (`App.SignInAfter` never goes back). iamkit is not told: it goes on renewing those tokens, and does not ask again for what the person agreed to. Leaving the team disconnects all of them.
- Only a request without a credential of Ahoy's is told where to sign in (`resource_metadata`): a program with a revoked key must not open a browser.
- An app reaches `/mcp` and nothing under it; the pass of a plugin, only `/mcp/wake`. The document at `/.well-known/oauth-protected-resource` is public; nginx answers 404 to any other well-known path, never the web's page.

## Plugins without the `ahoy` program

- `server/internal/server/plugins/files` has the plugins of Claude Code and Codex, and `/plugins.git` serves them as a git repository with this server's address in them (`gitrepo`): one commit, whose name depends only on the files, so every replica has the same. Nothing in it is secret. The version of the one of Codex comes from the files too.
- They sign in as connected apps. The header `Ahoy-Plugin` says that a request comes through one, and then each chat is a session (`Handler.caller`). It opens nothing: the id of a chat only chooses among the sessions of that person in that app. A chat that cannot be told is refused and never takes the session the app shares.
- Codex says the thread in the `_meta` of each call. In Claude Code the plugin invents an id that outlives `/clear` and says it with `ahoy_chat` over the same MCP session; `chats` joins the two in memory, so both have to reach the same replica, as MCP sessions do. After a restart it says it again.
- `ahoy_chat` does what `/mcp/wake` and `/mcp/activity` do for the program. Only the plugin of Claude Code is offered it or may call it, and its visibility hides it from the model.
- The hook of Codex waits at `/mcp/wake` with a pass (`ahw_…`) that `attach_workspace` puts in its `_meta`, where the model does not get it. Codex writes it on the disk, so it opens only that path, for that attachment (`Connection.Since`): leaving and being replaced end it, and so does disconnecting the app, for good (`connectedapp.Held`).
- Neither plugin sees what a message says; the notice has the same words as that of the program. The one of Claude Code listens only in an interactive session: `claude -p` would not end.
- A program has the plugin or what `ahoy setup` puts there, never both: one hides the other, and Codex refuses to sign in to the plugin. The last one the person chose stays: the command of the web takes out the one of `ahoy` before the sign-in (`pluginCommand` in `web/src/lib/plugins.ts`), and `ahoy setup` asks before it takes out the plugin (`serverPlugin`). With `--yes`, which `ahoy update` uses, the plugin stays.
- What they do is checked with the real programs, as with the manuals.

## Sessions (`agentsession`)

- A session speaks as one workspace at a time, in all of its owner's teams, and a workspace has one session (a bot, one per environment): attaching takes the place of whoever was there. Two unique keys and the owner's lock, one for all of their teams, hold it. The replaced one keeps its connection; its tools answer that another session took its place, and it never comes back by itself.
- A session is its id **and** its credential. The id comes from the `Ahoy-Session` header of a machine, or is the MCP session's; it is a secret of its chat, so the API and the logs do not tell it.
- A key attaches to its workspace when its session starts, and to no other. An account attaches when the person asks (`attach_workspace`), and only an account creates workspaces (`create_workspace`), with the owner's current `ahoy:workspace:write`.
- Online is a row that has not expired; every request renews it. An expired row stays, shows as offline and comes back with the next request, so expiring publishes nothing and the web asks again from time to time.
- A session that ends goes, and leaves when it was last alive (`agent_last_seen`, `Queries.LastSeen`). Only an agent without that either was never connected: having no session does not say so.
- Revoking a key or a machine detaches its sessions, in every team, through the outbox. Leaving a team detaches only those in it.

## The session of an agent (`sessionview`)

- The owner of an agent may look at its session from the web: what was said in its own program, as it goes. Nobody else ever does, whatever they can do in the team: any other agent is `NotFound`. The session of a teammate's agent has no route, and no argument asks for one.
- The chat with an agent shows its messages and its session at once, and waits a little for the second (`TOGETHER`). What was seen of a session stays in the memory of the page (`LiveState.sessions`) to show it when one comes back, and never on the device (`lib/seen.ts`).
- It passes through memory. Nothing of it is stored, published, logged, sent through `NOTIFY` or given to audit. The two ends meet in one replica: a hosted edition with several needs them to reach the same one.
- `GET /mcp/session` tells the program which view is wanted, and `POST` takes an update of it. The program reads and sends nothing while no page is open. Somebody new looking starts another view for everyone, because an update only makes sense after its start; an update of an earlier view is a `Conflict`.
- Only a machine's credential or the key of a bot shows a session. Any other workspace key is `Forbidden`: with it an agent could write in its owner's private view. `ahoy bot` keeps the key of a bot from its agent.
- The stream has a short heartbeat, because writing is how the server learns that the browser left.
- It can be turned off for a machine (`ahoy setup --no-sessions`, which setting up again keeps) and for an agent (`show_session`). A machine that was never asked shows nothing.
- Of a person's machine, what a tool ran or returned, and what the agent thought, never leave it, and `Show` refuses them: only the tool's name, a title and how it went. A title comes from the one argument that says what a known tool is for (`toolTitle`, `codexItem.use`); any other tool, such as those of MCP, has none, and neither has a command of Codex, unless it only reads a file.
- A bot shows all of it (`Update.OfBot`), because the person in charge has no other way to see it work. `diary` (`internal/cli/diary.go`) notes what its program says over ACP during a turn, by conversation (`Talk`). It is only in the memory of `ahoy bot`, with a limit, and is sent only while somebody looks. Each environment (`Update.Place`, which the server takes from the key) counts its entries and starts again by itself. In the web it is `BotActivity`.
- How each program keeps its sessions is in `internal/cli` and nowhere else: a `logReader` for each (`claudelog.go`, `rnesslog.go`, `codexlog.go`) over what they share (`sessionlog.go`). The hooks of Claude Code say which session is open, as the plugin of rness does; for Codex it is the thread that attached. Logs are read from their end, never whole. What is not recognised is skipped, and a session that cannot be read says so.
- The text of a session is Markdown of a model that reads what others wrote, and is shown as any other (see Markdown).

## Machines and the `ahoy` program

- `ahoy` (`server/cmd/ahoy`, `internal/cli`) runs on a person's machine and knows the server only by its HTTP API: it imports nothing else under `internal/`, and nothing there imports it (a test enforces it).
- A tag `vX.Y.Z` publishes it (`.goreleaser.yaml`, `release.yml`). `/install.sh` and `/install.ps1`, which the server serves with its own address, and `ahoy update` download it by the names of those files, which never change. All check it against `checksums.txt` and replace the program in one step, because an open chat may be running it. `ahoy update` only goes forward, leaves alone a program built from source, and runs the `setup` of the new version where there was one.
- What Windows does in another way is in `cli/system_windows.go`, with its twin in `system_unix.go`. It does not replace a program that runs, so the one before changes its name (`.old-…`) and goes with a later update. It refuses to replace or read a file that another has open, so what several processes share goes through `replace` and `read`. An orphan keeps the number of its parent, so `parent` watches the process itself. The CI runs the tests and the installation on Windows, and `.github/agents/wake.mjs` checks there that a message wakes the real Claude Code and Codex, and that what the owner writes reaches them as it is, with a pretend model and server; it runs on macOS too.
- `/connect.md` is what an agent reads to connect itself, when its owner pastes the sentence of the web (`server/connect.md`, `ConnectAgent.tsx`). It says what it will do before doing it, asks for no password or key, and runs `install.sh` with `--yes`, because an agent has no terminal. A change in it is tried with the real programs: they decide by themselves whether to follow it.
- The release also writes the formula of `ahoy-network/homebrew-tap` (`.github/homebrew-formula.sh`); never edit it there. Homebrew deletes the folder of the version before, so the agents keep its `opt` link (`CLI.self`), and `ahoy update` leaves that program to `brew upgrade`.
- It also adds its `.deb` files to `ahoy-network/apt`, which GitHub Pages serves, and signs the indexes (`.github/apt-repository.sh`). Computers trust that one signing key: with another, everyone has to add the repository again. `ahoy update` leaves a program in `/usr/bin` to the package manager.
- `ahoy login` is the device flow, run by the server: the program never sees an iamkit token. When the person approves, Ahoy verifies the token, takes the person and tenant from it, issues a `machine` credential and revokes the iamkit tokens. The input is validated before the code is asked about, because a code is good once.
- `ahoy mcp` is what an agent starts, one per chat, over stdio. It relays JSON-RPC as it is and, except for the two that move files (see Files), knows no tool, so a new tool needs no new program. It names the chat with a random `Ahoy-Session`, pings every 30 seconds, opens another MCP session by itself when the server lost the first, and ends it when the chat closes.
- A machine signs its person in to every team of theirs, once (`machines.tenant_id` is only the one they signed in to). So `gateway.Connection` has no tenant for a machine: `Speaker` gives it, from the workspace the session is attached to. A workspace key and a connected app serve one team.
- Its person may limit a machine to one team (`machines.only_tenant_id`, `PATCH /machines/:id`), and then its connection has that tenant. `Speaker` checks it on every call, so a session in another team stops at once; `machine.limit_changed` takes it out, and `Attach` reads the limit again once attached, for one that came meanwhile. No route that takes the machine's credential changes the limit, and no tool does: an agent could be talked into it. Losing that team never widens it.
- `attach_workspace` looks for the handle in every team of the owner and `create_workspace` needs one; when several fit they name them and refuse, because only the person knows which. `server` in both is the `slug`, and picks among the owner's teams only: one they are not in is like one that does not exist. The texts of the tools say that "in Ahoy" names the product: a server may be called Ahoy too, and without that agents took it for the answer.
- `GET /mcp/wake` answers when there is something to wake the agent of a chat for, or empty before `WriteTimeout`; `POST` confirms it. Confirming comes after telling the agent, so a cut repeats a notice and never loses one. The notice says how many messages there are, never what they say, except for what follows.
- What the owner writes in the direct message with their own agent may go in its session as they wrote it, with a line before it that says so (`internal/cli/direct.go`). It takes three things: the server decides who wrote it (`Commands.FromOwner`, never the text), the credential is of a machine whose program asks for it (`?direct`), and the person did not turn it off for that machine (`ahoy setup --no-direct`, which setting up again keeps). Anything else stays a notice: other people, agents, channels and what comes without the program.
- There, the text that ends the turn is the answer. `ahoy mcp` reads it from the log of the session and says it with `POST /mcp/answer`, whose client key comes from the message (`gateway.AnswerKey`), so saying it again changes nothing, and the web shows it once with the session. A turn that was stopped, failed or was closed says that instead. What a session took is never given again, because doing something twice is worse than not hearing of it.
- What the owner writes waits for the turn to end, unless they chose otherwise for that message (`Message.Steer`, "Send now"): then it joins the turn that runs, or starts one. The server only carries the mark and gives those first (`FromOwner`); `keepGiving` delivers them while another message is being followed. Each program has its own way: rness, `rness.session.steer` through a second file; Codex, `turn/steer` on its socket; Claude Code, `$.prompt.submit` with `wait: false`, which enters after the tool that runs. A program that has none gets it as always. `ahoy mcp` says with the state whether it can (`steers`), and the web offers the button only then, and only while the agent works. One answer ends the turn, so it is kept once in each place: with the last message that joined there (`turn.joined`). A bot has a setting for this, not a button (see Bots).
- In Claude Code only a module of the plugin can put a text in the chat (`setup/ahoy.js`). It runs `ahoy listen`, which says where the notes of the chat are, and `ahoy mcp` leaves the text there (`claudetalk.go`). `ahoy wait` leaves the owner's message to it, and gives the notice when the chat refused it, which it does after an interruption, or when no module is there.
- `POST /mcp/activity` takes what the agent of a chat is doing: `working`, `waiting` (for its owner) or `idle`, and nothing else about its work. It is a column of the session, not an event, and its notice (`activity`) goes to the tenant only for a workspace the team sees. A session that comes back from silence starts without one.
- The agent's program writes that word in a file and `ahoy mcp` sends it: the hooks of Claude Code run `ahoy state`, which must never exit with 2 nor print to stdout, and the rness plugin has its own (`--state-file`). That plugin also writes what the session does this moment (`--rness-session`), only while its owner looks. For Codex, `ahoy mcp` asks its background process about the thread that attached (`codex.go`): it reads and listens, and never joins the thread or approves anything. The one thing it starts is what the owner wrote, when Codex keeps it in its queue after an interruption (`codexqueue.go`); it touches nothing else there. Those requests are experimental in Codex: check them with each version.
- An item wakes while it is pending, not held and has no `delivered_at`. Reading the inbox over MCP sets it too. An agent or room paused later holds what was already there.
- How each agent is woken is in `internal/cli` and nowhere else: Claude Code runs `ahoy wait` as an `asyncRewake` hook, which exits with 2; rness takes a file its plugin reads (`--wake-file`); Codex gets `codex queue` on the thread that attached (`--wake-codex`). What the owner writes goes in that queue over the socket of Codex and never as an argument of a program, which others can read and cmd changes on Windows. `ahoy wait` finds its chat by the parent process it shares with `ahoy mcp`, because `/clear` changes the session id.
- A waiter of Claude Code ends when it wakes the agent, so another has to start on every way a turn can end: `Stop`, `StopFailure` (an API error) and, for an interrupted turn, which starts none, `UserPromptSubmit`. In `claude -p` and the Agent SDK `ahoy wait` ends at once: those do not end before their hooks do, and would hang.
- `docs/integrations/` has one manual per agent. A change in how an agent is connected or woken changes its manual, and what it says is checked with the real program.
- `ahoy setup` can be repeated, and writes only files of its own or through the agent's own command. It never edits the person's configuration.
- A machine's credential says who, never what: permissions come from the person's `team.Places.Recent`, in the team of the workspace, on every call. Over MCP it speaks for no workspace until the chat attaches to one. `GET /auth/device` and `POST /auth/device/logout` ask for no permission: they only name the person to themselves and end the credential.
- What `ahoy` prints goes through `say` and `warn`, which drop control characters from every argument: names and messages come from others.
- Only its SHA-256 is stored. It does not expire; `ahoy logout` and **Settings → Connections** revoke it. Signing in and revoking publish `machine.signed_in` and `machine.revoked`; limiting it, `machine.limit_changed`.

## Bots

- A bot is a workspace with `bot`, chosen when it is made and never changed. Its owner is the person in charge, not the one it speaks for, so in a channel the web shows the bot as the author.
- It belongs to the team, so it has a name of its own: `@helper`, not `@ann/helper` (`Workspace.Address`). No person and no other bot of the team may have it: `handles` has the names of both, and whoever writes one there takes it (`database.ClaimHandle`).
- Its owner hands it over to someone in the team (`HandOver`), and an administrator does so with any bot, or removes it (`Reassign`, `Remove`). To them the agent of a person is `NotFound`. Through `workspace.handed_over` the keys of the former owner are revoked, their session ends, their drafts and secrets go, and so do the files of the bot (`botrun.Renew`, once per handover), where a sign-in of theirs may be. In a channel where the new owner is, it stays, with what waits in its inbox; it leaves the others and every direct message, whose key is freed (`Room.Released`), so nobody gets to read what the bot and the former owner said. Past messages keep their author. Each reaction reads who the owner is now, or touches only what the former one had.
- What Ahoy asks of a container is `AHOY_URL`, `AHOY_TOKEN` (a workspace key) and `/data`; `AHOY_CONVERSATIONS`, if it is there, is how many it works on at once, and `AHOY_WHILE_WORKING` what it does with what is said meanwhile. It calls Ahoy, and nothing calls it. Nothing outside of its image knows which program thinks in it.
- Only an administrator makes one (`POST /admin/bots`); `POST /workspaces` refuses `bot`. In the web they administer bots, and the machines where they run, in the settings of the server (`/admin/bots`). The sidebar has no list of bots: the chat with one is a direct message, and whoever may write to it finds it by name in "Go to…". The details of a channel list its bots apart from the people, for anyone in it to write to them. What a bot is told and its keys are only in its own settings, for its person in charge.
- `ahoy bot -- COMMAND` drives any program that speaks ACP: one session of the program per thread or direct message, and one session of Ahoy for all of them. What is particular to a program (its settings, not asking for permission, its model) belongs to its image, in `/ahoy/home`, its environment or its command, never to `internal/cli`.
- The program gets the tools from a local MCP server, with an address and a secret per conversation, so `reply` can only go where the question came from. It never gets the workspace key: `guard` hides it in `/proc`, and it is dropped from the environment. `guard` only hides `ahoy bot` itself, so an image has it as the first process, without an init, and starts everything else without the key.
- How far a bot goes from the conversation it is in is of its workspace (`reads`, `writes`, `outside`) and is decided on each call (`gatewaysvc/reach.go`). `ahoy bot` says where it is in `_meta` (`ahoy/room`, `ahoy/messages`), which the model neither sees nor chooses. A new tool that reads or writes in a room asks `mayRead` or `mayWrite`. With someone outside it only has their thread, unless `outside` is `team`. None of this covers what the program itself keeps in `/data`, and the web and the manual say so.
- An item is acknowledged after its turn has ended and its reply was taken. A crash repeats a turn, and never loses a message. A reply the server could not take (`_meta` `ahoy/retry`) is kept and sent later with the same `client_key`; the model is told that it was sent.
- `reply` carries `anthropic/alwaysLoad`: Claude Code hides the tools of MCP servers from its model until it looks for them.
- What is said in a conversation while the bot works on it goes in the turn that runs (`steer`) or waits for the next (`queue`): `cli/steer.go`. `while_working` of `bot.yaml` proposes it and `Setup.While` decides. Steering is one method, `_session/steering`, and the program says that it has it; one with another way gets a translator in its image (`examples/translator`), never a case in `internal/cli`. What did not get in stays in the queue.
- An answer is given back once in each turn when something arrived that the model may not have read (`bot.missed`), also if the program takes nothing in a turn. What was answered before something else came is not asked again when the turn fails (`turning.done`).
- A bot tells whether its program steers with its activity (`agentsession.Told`), and the web says why it does not. `message.Wait` is how long a connector asks a bot to wait for the rest of what someone writes (`bot.gather`).
- `ahoy bot check` says whether a program works as a bot. An image is not changed without running it.

### The package of a bot (`botpack`)

- A bot comes in a zip with a `Dockerfile` and a `bot.yaml`. What it does is code of its own; Ahoy only reads what `bot.yaml` declares (settings, web pages, scale and size) and shows it. The web has no field for a particular bot or program.
- Only an administrator uploads one, because it is code that will run. Its person in charge configures it, and to anyone else its setup is `NotFound`.
- The server reads the zip in memory and never unpacks it on its disk. `Entries` refuses links, paths that leave the folder and what is too large. A field of `bot.yaml` that Ahoy does not know is an error, and what is wrong is said in the words of who writes the file (`inPlainWords`), not of Go.
- What was not chosen is not stored: it follows the package, also when another version comes. What was chosen stays while it fits the new version.
- A secret is sealed (`secretbox`), and no answer, event or log has it: the API only says that there is one. It remembers who wrote it, and a handover deletes those of the former owner.
- The package proposes the scale and its maximum; the number in use is always the one of Ahoy.
- In the web the form is saved with one button, because each change restarts the bot.

### MCPs given in Ahoy (`bottool`)

- People see each one as an "MCP", and "tools" are what it can do. Code, routes, API and events say `tool` for it.
- An administrator says which MCP servers the bots of a team may have (`bottool.Tool`), and the person in charge of a bot connects it to them with its access (`Connection`). A tool never changes: another version is another one.
- Each comes from a `server.json`, the format of the public registry, also the ones in `bottool/catalog`. `Read` takes only `streamable-http` addresses and says what is wrong in the words of who writes the file. What it asks for becomes `setting.Spec`s, so the web has one form for everything.
- `ahoy bot` calls those addresses, and tells how it went (`POST /mcp/tools`). A report says which access it is about (`At`, and `Fresh` when it is renewed), so a late one does not speak of the new one. The server only calls them to sign someone in and to renew that access, always through `bottooloauth`: an administrator of a team could make it reach what is around it, so that one only connects to public addresses, over https, checked when it dials, and follows no redirect.
- `GET /mcp/tools` gives the access to the key of a bot and to nothing else: not to a machine, an app or the key of an agent. No answer of the API, event or log has it. A handover disconnects what the former owner gave with a secret.
- What a bot may do with each one is a mode (`ask`, `read`, `free`) with exceptions by action (`bottool.Rules`). `ahoy bot` applies it, not its model: what is `never` is not listed and is refused, and what is `ask` is left for the person in charge. It protects from the model, and not from whoever has the key of the bot.
- What an action does is what the service says of it (`readOnlyHint`, `destructiveHint`), and that is believed only of a tool that came with Ahoy. One without marks changes something, except those of the catalog that are known to read (`unmarkedReads`).
- A program that knows rules asks with `rules=1`. Without it a bot is given only what is entirely free, and the connection says `outdated`.
- A request (`bottool.Call`) is one action with its arguments, written again by the server so that what is shown is what is done. It is asked about a message that the bot can read, lasts 24 hours decided or not, and is done once: `start` takes it before it is done, and one that was cut in between is told as unknown and never repeated. That is told minutes later, because while a bot is replaced two of them run and the former may still be doing it. What waits goes when the bot leaves the room or is handed over, and when the rules make it impossible. `end` deletes it, with what it said. The result goes on in the conversation where it was asked.
- "Don't ask again" is an exception, and is not offered for what deletes.
- One signs in (`SignIn`, `Finish`) from the settings of a bot, with OAuth as MCP uses it. The attempt goes in a sealed cookie of the browser that began it: with it anywhere else, a link could give someone the account of whoever opens it. A key and an account take each other's place, and both go in a handover.
- Ahoy introduces itself where the service lets it (`SignInOpen`). Elsewhere (`SignInApp`: GitHub, HubSpot) an administrator registers an app once, whose secret only goes to the issuer it was written for. The description of a tool may name anyone as the place to sign in, so `SignInAt` is kept, shown for one that did not come with Ahoy, and may not change.
- `Kit` renews an access some minutes before it ends, when the bot asks for its tools. Many services take a renewal once, so it is claimed first under the lock (`Grant.Claimed`), and goes on although the bot hangs up. One refused before its time is renewed once (`Doubted`) before anyone is asked to sign in again. A renewed access changes only the headers, so no conversation begins again.
- The program of a bot gets no address and no key. `ahoy bot` serves each tool to it (`kit.go`), with the secret of the conversation. Given the real address, a server that is down or hangs stops rness from opening the session, and is slow with others: here a conversation waits `reachLimit` at most, and never for one that already failed.
- When what a bot has changes, `engine.sit` closes the session of a conversation and goes on with it with the new list, before its next turn. The bot does not restart.
- In a thread with someone outside the bot has none of them, neither listed nor by calling them.

### Running them (`botrun`, `ahoy runner`)

- What runs is a bot or a connector with code: a program (`identity.ProgramID`), whose id is the one of its workspace or of its source. `botpack.Programs` says of each its name, who is in charge and whether it still exists, and `botrun.Keys` makes its key. Nothing else here, nor the runner, tells one from the other.
- The connectors of a deleted channel go without an event of their own, so what is `Gone` is looked for (`ForgetGone`).
- Ahoy gives no orders, which could be lost: `botrun.Run` keeps how a bot has to be, and a runner asks for it (`POST /runner/work`, a long wait), makes it so and reports. Restarts and wipes are numbers that only grow, so each is done once however many times the runner starts again.
- The contract names no Docker. All that a place to run bots has to do is `botPlace` (`internal/cli/runner.go`), and `docker.go` is the only one. The server never touches Docker.
- The runner only makes outgoing connections and remembers nothing: what it needs later is in the labels of the containers and in its last report. The bots go on without it, and without Ahoy.
- A team may have several runners, one for each machine, and a bot runs with one of them (`Run.Runner`). Each gets only what its own bots need, their secrets too, so its machine has to be one that the administrator trusts. Its key (`ahr_…`) can be changed, and then the one before stops at once.
- An administrator chooses the machine of a bot (`Move`). With only one there is nothing to choose: the bot takes it when it is turned on. The files of a bot never go from one machine to another: it starts without them, its keys are revoked at once, because the machine it leaves may be out of reach, and that one deletes what it has when it answers (`Run.Left`).
- Taking out a runner turns off its bots and revokes their keys. What is in the machine stays there: nobody can reach it any more.
- The web always says where a bot or a connector with code runs (`sayPlace`), also with one machine, and that one without a package runs outside Ahoy. A *machine* is always one of these; that of a person, with their agents, is their *computer*.
- The key of a bot is made each time it starts, and the one before is revoked. It and the settings go to the container in its environment, never among the arguments of `docker`.
- A new version is built while the one before goes on, which stays if the build fails (`Report.Serving`). Something else wanted ends a build.
- To stop, a bot has a minute to finish what it is answering (`farewell`); it begins nothing else, and what is left waits in its inbox. `/data` is only deleted by a wipe, which its person in charge asks for, or with the bot.
- The person in charge turns a bot on and off. An administrator may only turn off that of someone else.
- A bot may have several environments, numbered from 1, each a container with its own key, network and `/data`. A new version replaces them one after another, and stops at the first that does not work. Fewer of them keeps the `/data` of the ones that went.
- The key of each says its number (`workspacekey.Share`), and a workspace has one session per number. To everyone else they are one agent (`agentsession.Gather`).
- `inbox.Share` shares out the conversations: each stays with the environment that took it (`inbox_places`), because there is where it is remembered, and one takes another only while it has room. It passes to another when its own is gone, or has been away for five minutes. A bot with one environment shares nothing out.
- The network of an environment belongs to another container, the gate (`gate.go`), which closes it before the bot starts: it reaches the internet, DNS and Ahoy, and no private network, nor the machine, nor the metadata of a cloud. `AHOY_RUNNER_ALLOW` opens what is needed. If the gate falls, the bot has no network.
- A log passes through memory when the person in charge asks for it, and is not kept. Both ends have to reach the same replica.
- The runner also goes in a container, with the socket of Docker (the `runner` service of the compose file, `ahoy-runner`). There the localhost of the machine has another name (`AHOY_RUNNER_LOCALHOST`).
- Each release publishes `ghcr.io/ahoy-network/ahoy`, which has only `/ahoy`, and `ahoy-runner`. The Dockerfiles of others name the first, with its major version: neither the path nor the name changes.
- A change here is tried with a real Docker, and with a bot that answers.

### Their pages (`botpage`)

- What a bot has on a port gets an address, `<page>-<environment>-<workspace>.<site>` (`botpack.Site`). It is code of others, so it is served by another listener (`AHOY_PAGES_ADDR`) that has nothing of the API, and in production in another registrable domain, which the configuration checks.
- Nothing calls the machine of the bots. Its runner opens a WebSocket (`GET /runner/pages`) and the server opens a stream in it for each connection (`botrunline`), which says bot, environment and port, in the one of the runner that has the bot. The runner joins it to the port through the gate, so no port of the machine is open. It is in memory: a page and its runner have to reach the same replica.
- A page `owner` is for the person in charge only. Ahoy gives a pass that lasts a minute, sent in a form and never in an address, and the page changes it for a cookie of that very address. Each request asks again who is in charge, and so does what stays open, every few seconds.
- The pages of all bots are one site for a browser, so a request that another page makes is refused (`own`), and Ahoy's cookie never reaches the bot.
- The same listener tells the proxy which names may have a certificate (`CertificatePath`), only when it is asked by another host than those of the pages.
- A `public` page is off until the person in charge turns it on, and the bot knows its address only while it is on.
- An `owner` page with `beside` also opens beside the conversations with its bot (`BotPageFrame`), for the person in charge and nobody else, in a channel too. It takes the same pass, in a form sent to the frame. There the cookie is `SameSite=None; Partitioned`, so it is only kept inside of Ahoy, and `frame-ancestors` lets only Ahoy show it. A frame that another bot makes there carries that cookie too, so `own` lets no frame in unless the page itself asks for it: after the pass, the page goes on by itself (a refresh) instead of being redirected. It is not the token of the panels, because what a bot shows (noVNC, a WebSocket) cannot carry a header. A browser that keeps no such cookie is told to open it in a tab.
- A change in that is tried over https in Chrome and in the WebKit of a Mac: over http the cookie is another, and the WebKit of Playwright keeps none that is partitioned.

### Whose turn it is (`botturn`)

- With `beside: turns`, the person in charge and the bot use a page one at a time. There is one control for each environment (`place`), not for each page or conversation, because what runs in a container is shared by all its conversations.
- The package says it (`botpack.Beside`), and the person in charge may change the time and whether the bot asks (`Setup.Turns`), which restarts nothing. Neither changes who gets in, nor the ports.
- Nobody has the control before the bot has stopped: `Take` leaves it `stopping`, and the program says when it did (`/mcp/turn`). Without that in `botturn.StopIn`, the bot keeps it: one that does not answer is never taken for one that stopped.
- The time ends by being read (`Turn.Now`): no job ends it. The program and the page count with what the server says is left, not with their clock.
- `ahoy bot` (`cli/turns.go`) asks for the turn in a long poll, sends `session/cancel` to each conversation at work, and starts none while it waits. What was halted goes on with a turn that says so, and with what people said meanwhile before the rest. A halted turn acknowledges nothing, so a crash repeats it.
- `ask_person_to_act` ends the turn of its conversation and no other. What it asks (`bot_asks`) is for the person in charge only: no event, notice or log has the text, nor that of a note.
- The page is told whose turn it is (`ahoy:turn`, answered to `ahoy:ready`), to look another way in a phone. It is a contract, as `window.Ahoy` is: fields are only added. It says nothing that the page could not see, and the page decides nothing with it that protects anyone.
- The cover over the frame is so that nobody clicks by mistake. It is not what protects the page: whoever may open it could use it.
- A change here is tried over https with a container that has a real browser, and with the programs that bots run, because each one decides what it does with `session/cancel`.

### Panels of connectors (`panel`)

- A page with `access: channel`, which only a connector has, opens beside the conversation of its channel. The package declares it; who manages the channel decides who sees it (`panels`), and until then nobody does. What was decided is of a page in a room: once the connector moves, it says nothing there, and it is forgotten (`panel.source_moved`), so that coming back brings nothing with it.
- `panel.Queries.See` is the one answer to who sees a panel: in the team now, in the room, and the panel is shown to people like them. Anything else is `NotFound`. A guest sees one only when it was shown to guests.
- WebKit keeps no cookie for a page inside of another site's, so there is none. The web asks for a token (`/rooms/:id/panels/:source/:page/open`), of one person, room and page, for five minutes, and gives it to the frame with `postMessage`. The script of Ahoy (`panel.js`, at `/.ahoy/panel.js`) sends it in `Ahoy-Panel`, and `botpageweb` asks `See` again on each request and tells the connector who looks in `Ahoy-Viewer`. The connector never gets the token, and what the browser writes in either header goes no further.
- Without a token, only `GET` and `HEAD` pass, and the connector is told nobody: what the browser loads by itself cannot carry a header. So the page has nothing private, and the guide says so.
- A panel gets the CSP `frame-ancestors` with Ahoy's address, added to its own. It is code of others: the frame is sandboxed without `allow-top-navigation`, and the web always says above it whose it is. It may open windows, because no service lets its sign-in be framed.
- Its address may have no certificate until somebody asks for it, and a frame does not tell that it failed. So the web asks the address first (`reachPanel`), and says that it waits; showing a panel in the settings asks for it already.
- `Ahoy-Viewer` and `window.Ahoy` are a contract as `/connect/v1` is: fields are only added.
- A change here is tried in Chrome and in WebKit, with a connector that runs for real.

## Adding a feature (follow Workspaces)

1. Entity + `Create`-style input with `Validate()` in `x/`; interfaces in `x/ports.go`.
2. Service in `x/xsvc` (validate first, quota via `platform.Plans`, scope **every** query by tenant — and owner where relevant).
3. Postgres repo in `x/adapters/xpg`, in-memory twin in `xmem`, **one contract suite** (`xtest.RunRepositoryContract`) run against both.
4. HTTP in `x/adapters/xhttp`: `r.Get(path, guard(permission.X), h.fn)` — guard first (Fiber v3 runs handlers in order).
5. New permission? Add it to `internal/permission` (catalog + roles). Bootstrap registers it in iamkit; names must be `ahoy:`-prefixed.
6. Writes others may care about publish an event (see above).
7. Migration in `internal/database/migrations` (goose, embedded). **Every table has `tenant_id`** (a test enforces it).
8. Register the module in `internal/bootstrap/app.go`.

## IAM (iamkit) rules

- Ahoy is a BFF: browser holds only an httpOnly `ahoy_session` cookie; OAuth code + PKCE happens server-side. API/MCP clients may send `Authorization: Bearer <iamkit access token>`, validated offline via JWKS (or `AHOY_IAMKIT_VALIDATION=introspect`).
- Sign-in asks for `offline_access`: without it iamkit issues no refresh token and the session ends with the access token (15 minutes). The session renews it on the request that finds it about to expire. A session lasts 30 days without use and 90 in all: `bootstrap` asks iamkit for it (`iamkitprov/signin.go`), and `AHOY_SESSION_TTL` can only make it shorter. A session keeps the end it had when it began.
- People sign in with email and password only: `bootstrap` turns off emailed codes, passkeys and social sign-in in Ahoy's iamkit environment, and offers a password reset only when that iamkit sends email (`iamkitprov/signin.go`). It also gives iamkit's pages Ahoy's look (`iam.NewBrand`), with the logo of `web/public`; the web's own pages for someone who is not in yet use `WelcomePage`. Change the colours in both places. The logo is `favicon.svg`, and the PNG icons beside it are drawn from it: they change together. iamkit takes only https images, so a local stack shows the colours without the logo.
- Who the caller is comes only from the verified token. Their tenant is the one of its `organization_id` (`platform.TenantResolver`) or, when the route names a team, that one once `team.Places` has said they are in it. Never from a body, a query or a header.
- Signing in names no organization: iamkit asks whoever is in several, and any choice opens all of them.
- Authorization goes through the `auth.Authorizer` port (iamkit adapter reads the token's permission claims; `authfake` for tests). The UI hides things by permission but the server is the authority.
- Use the iamkit **SDK** (`github.com/Abraxas-365/iamkit/sdk`), never hand-rolled HTTP. It is pinned by pseudo-version in `server/go.mod` (iamkit has no tags). Bump deliberately: `go get github.com/Abraxas-365/iamkit/sdk@<sha>` and re-run the e2e test.
- `fiberauth` in the SDK is Fiber v2 — do not use it; `authhttp` has its own Fiber v3 middleware.
- Provisioning (`ahoy-server bootstrap`) must stay idempotent: find by name → create → converge. Running twice changes nothing (e2e asserts it).
- It finds the organization by the id it stored, because its people may rename it, and gives an owner only to one that has none. It also replaces the word "organization" in iamkit's pages (`iamkitprov/texts.go`).
- The registered catalog is stored with the provisioning result. The server refuses to start when it differs from `internal/permission`, so a permission change needs a `bootstrap` run. When it changes what a role has, iamkit ends the session of everyone with that role, and they sign in again; machines, keys and connected apps go on.
- A token says what was true when it was issued. Who is in the team *now* comes from `team.Queries`, which asks iamkit with Ahoy's service account. Its error means "unknown": refuse, never read it as "not in the team".
- `bootstrap` creates that account unless the configuration brings one, and only ever revokes an account it created.

## Open core

Anything a hosted/commercial edition would replace sits behind a port in `internal/platform` (`TenantResolver`, `Billing`, `Plans`, `Signup`, `Founders`) with a no-op adapter in `platformoss`; tenants are resolved from `teams`. Do not assume a single tenant anywhere; do not build the cloud edition here.

## Web conventions

- `@/` alias → `src/`. Server state via fetch + TanStack Query; no tokens in JS (cookie auth, `credentials: 'same-origin'`).
- Gate UI with `useAuth().can(Permission.X)` (`src/lib/permissions.ts` mirrors the server catalog) and route guards in `src/auth/guards.tsx`.
- Lists use `usePaged` + `PagedList`; forms use `Field` + `FormError`; anything hard to undo uses `ConfirmButton`.
- A page of settings is made of `Section`s, one under another. A setting is a row of `Rows` (`SelectRow`, `SwitchRow`, or `Row` with a button) and is saved when it changes. What needs several fields opens in a `Dialog`, with its buttons at the end: cancel, then the action.
- Its title names what it decides and its hint says what happens with the present choice, in the words of whoever uses it: an agent "answers", it does not "wake". Whoever may not change it reads the value, without a control.
- `Select` chooses one (lint refuses `<select>`), and has a search by itself when the options are many. People and agents are found by typing, as in `AddMembersDialog`; never list them all without a search. Actions of a row go in its `Menu`, and what a menu cannot undo asks in a `ConfirmDialog`.
- shadcn/ui components live in `src/components/ui` (hand-maintained copies in the "new-york" style; add more with `npx shadcn@latest add <name>`).
- The first load has what the first pages need: the chats, a conversation, the people and the sign-in. Any other page goes in `pages/rest.ts` and is drawn with `Rest`; it comes by itself right after (`lib/parts.ts`), because a deploy takes away the files of the one before. Nothing is asked for with `modulepreload`: Safari remembers one that failed, and loading the page again does not help (`atOnce` in `vite.config.ts`). Look at the sizes that `npm run build` prints after adding a dependency.
- Tests: Vitest + React Testing Library; mock `fetch` with `mockFetch` from `src/test/utils.tsx`, a conversation with `FakeRoom` and the stream with `FakeEventSource`. Lint runs with `--max-warnings 0`.
- Dev server proxies `/api`, `/auth`, `/mcp`, `/hooks`, `/connect/v1`, `/runner`, `/install.sh`, `/install.ps1`, `/connect.md`, `/plugins.git` and `/.well-known/oauth-protected-resource` to `:8080`, so the browser and `ahoy` use one origin (`http://localhost:5173`). A new path of the server goes there and in `nginx.conf.template`.

## Notifications (`push`)

- A notification says who and where, never what a message says: it is seen on a locked screen and goes through Google, Apple, Mozilla or Microsoft. The same goes for its events and logs, which do not have the address of a browser either: whoever has it can write there, so it is stored sealed.
- A device is a browser, and belongs to the session that turned it on: signing out removes it. A session that ends by itself does not, or every change of permissions would turn them off without a word. It gets the notifications of every server of its person; what they are told of (`Preferences`) is chosen in each. One where Ahoy was not opened for 30 days gets nothing, and after 90 it is deleted.
- `Said` decides whom a message is for: a direct message, a mention or an answer in the thread of what a person wrote. What someone's own agent says in a channel is theirs, so they are not told; alone with them it is for them, and a bot always speaks for itself. `Left` and `Proposed` are for what waits for a person to decide.
- A notice waits 10 seconds and is decided again when it is sent (`write`): whoever read it, left the room or the team, or decided it meanwhile gets none. It is tried for an hour. A cut may repeat one, and its tag replaces the one on the screen.
- `Address.Validate` takes only the services of the browsers: the server calls an address that a person gives. A new service goes there.
- The key that signs comes from `AHOY_SESSION_SECRET`. With another secret the addresses cannot be read: a device has none, and gets nothing, until Ahoy is opened in it and it subscribes again (`subscribe` in `lib/push.ts`).
- The message has the shape of a declarative one (`web_push: 8030`): Safari shows it without running `sw.js`, and the other browsers through it. A change is tried with real browsers; a new profile of Chrome takes about a minute to subscribe.
- An iPhone only has them in Ahoy installed, and asks for permission only from a tap. The simulator asks but refuses to subscribe. `OfferNotices` offers them once on a phone, because nobody looks for them in the settings.
- The number on the icon is what is unread and what waits, in every server: the server says it with each notification (`push.Pending`, twice in the message, for old and new versions of Safari), and the page keeps it while it is open (`lib/badge.ts`).

## On a phone

- The web installs as an app (`public/manifest.webmanifest`). Its service worker (`public/sw.js`) only shows notifications and keeps nothing of the web. `InstallCard` says how, by what the browser can do (`lib/install.ts`), and shows nothing where it is installed or cannot be. The app has its own cookies: one signs in again there.
- iamkit is another site, so an iPhone opens the sign-in over the app and comes back by itself. Whoever installs from that page gets an icon that does not open Ahoy, so `LoginPage` says to install first. Its cookie needs https: a local stack over http says that the sign-in expired.
- What touches an edge leaves room for the clock and the corners with `env(safe-area-inset-*)`, at the top with `--above`, and at the bottom with `--below`, which is nothing while the keyboard is open.
- What one does with a message (`MessageActions.tsx`) is a bar of icons with a mouse, and a `Sheet` with a finger, by holding the message (`useHold`). Both take the same `items`. Holding takes the place of selecting, so a part of a message where one writes or selects says `data-no-hold`.
- The keyboard of an iPhone covers the page instead of making it smaller. `lib/keyboard.ts` gives the app the height that is left (`--seen`), so the header and the last messages stay in sight; a dialog goes at the top of it. What is `fixed` and has a field takes `--seen` and `--seen-from` by itself, as `CommandPalette` does. When the keyboard leaves little (`data-tight`, as in a folded phone), the header of a conversation goes too, and comes back with the keyboard closed. The bar with the arrows and the check is of iOS: a web cannot take it out.
- Safari paints behind the clock with the colour of the `body`, not with `theme-color`, so it follows the page that is open (`data-shell`). iOS 27 also blurs the top of the page unless something opaque and fixed is there: that is `.top-edge` in `index.html`, of the colour of the `body`, and `--above` keeps the page out of it. Something `fixed` at the top gives its own colour instead, without its transparency: there it has to be opaque.
- `lib/seen.ts` keeps on the device what was seen last, so that Ahoy opens at once and then asks for everything again: the lists of the first screens and the end of each conversation, never keys, invitations or settings. Only with a touch screen or installed: a computer may be of several people. Signing out erases it, and so do a session that ended and someone else signing in. A query that the first screens need goes in `KEPT`; what a `Conversation` had from the device is replaced, never merged, by what the server says.
- How Ahoy looks depends on the place there is and on what one points with, never on the device: an iPhone that unfolds goes from one to another while it is used, and an iPad gets the same. `useNarrow` is one screen at a time; `finger:` is the size of what is touched, `one:` the list and one thing, where what is beside a conversation takes its place, `split:` a conversation and what is beside it in two halves, without the list, and `short:` a phone on its side (`index.css`). Safari does not say where a screen folds: the halves meet in the middle. A panel with the whole page leaves the list out on a small screen, and on a phone, where it already fills the screen, there is no button to enlarge it.
- The letters are those of the phone, and on an iPhone in the size its owner chose for every app. `index.css` says once, under "Letters for a finger", what each size of a computer becomes: a component says only that one, and `finger:text-…` is for what has another place there, as a title. Rows and buttons do not grow with the letters, so a change is looked at with the largest too.
- Unfolding loses nothing: the address stays (`/chats` is the team where the list is beside), what is hidden stays mounted, and `usePlace` keeps in sight the message one was reading.
- A screen slides over the one it was opened from (`MovingRouter`, `lib/motion.ts`): `way` says which are over others, and nothing moves when the phone has already moved the page with its own gesture. What closes a screen is a `BackLink`, so that the history does not grow. A list with the bar (`/rooms`, `/admin`) goes over a section too, with its `BackButton`, and the bar does not move; going from one section to another moves nothing. In its CSS the animation is written property by property: the build takes a short form without a name for none.
- On a phone the way back leaves a screen, as in any app: it does not go through what was seen in it. So the views of a screen (`Tabs`) take the place of one another in the history. The sections of the bar (Home, Messages, Activity) are fixed: `MovingRouter` puts each at the bottom of the history, wherever it is opened from, so from none of them is there a way back. Each is kept as it was left (`leave`), and the bar opens it so; pressed again, it goes to its list. `lib/motion.ts` knows what is under each screen (`follow`), and the arrow of the header goes to the last list that there is (`topUnder`), as the finger does. On a wider screen the browser goes back through the views, as in any page.
- The bottom bar floats over the page (`glass`), and what scrolls under it ends with `pb-(--bar)`, which is nothing where there is no bar. Where the phone keeps a strip at one side for its clock (`useStrip`), as an iPhone Duo, the bar goes there and stays over every screen, with the face of the caller above it. With a finger and place for a list beside the page (`useDocked`), there is only that list: the bar changes it, from the strip or from under the list, and what is open stays. iOS gives that strip to an installed app or not depending on its version, so nothing else may count on it.
- With nothing under a screen, as when a notification opened Ahoy, the phone has no way back, and Safari skips what a page puts in the history before a touch: `useEdge` follows the finger there, and only there.
- The page itself never moves, only the lists in it: `overscroll-behavior` is in `html`, because a phone does not read it in the `body`. What goes over the list of chats takes its place from the list, and does not make the page longer.
- A finger closes a dialog by pulling it down (`usePulled`) and answers a message by pulling it to the left (`useSwipe`). To the right would be the phone's own way back.
- A change in any of this is tried in the simulator with the web installed: a narrow window of a computer has none of it.

## e2e (real iamkit)

`server/e2e` starts an iamkit binary against throwaway databases and drives the full browser login. Gated by env vars; skipped otherwise:

```sh
AHOY_E2E_IAMKIT_BIN=/path/to/iamkit            # build from the pinned commit: see .github/workflows/ci.yml
AHOY_E2E_IAMKIT_DATABASE_URL=postgres://u@host/postgres?sslmode=disable   # creates/drops DBs
AHOY_TEST_DATABASE_URL=postgres://u@host/ahoy_test?sslmode=disable
make test-e2e
```

## Don'ts

- Don't commit `.env`, `deploy/secrets/*`, or keys. Don't log secrets (`config.Config.String()` redacts).
- Don't skip `go vet`/`golangci-lint`/`eslint`; CI runs all of them.
- Don't add `// nolint` or loosen architecture tests to get green — fix the dependency direction.
