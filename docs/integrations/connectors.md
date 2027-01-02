# Connectors

A connector joins a channel of Ahoy with something outside of it: a messaging service, a shop, an app of yours. It is a program that you write, in any language. All it needs is to make HTTPS requests and read JSON. You run it wherever you want, or [upload it](#with-code) and Ahoy runs it.

Take only the part you need. Each one works without the ones after it:

1. [Send notices](#1-send-notices): "the backup is done".
2. [Bring conversations](#2-bring-conversations): what Ana writes, in a thread of hers.
3. [Take the answers](#3-take-the-answers) to Ana.
4. [Give tools to agents](#4-give-tools-to-agents): book a table, look at an order.
5. [Link an account](#5-link-an-account), with a code that a phone scans.
6. [Be configured from Ahoy](#6-be-configured-from-ahoy): a token, or which conversations to bring.
7. [Show a panel in the channel](#7-show-a-panel-in-the-channel): a page of yours beside the conversation. Only when Ahoy runs it.

If you only send notices, you may not need a program at all: choose **Webhook address** when you add the connector, and you get an address that takes the same as a [Slack webhook](bots.md#what-it-answers-without-a-mention). For GitHub, or a service that posts a JSON of its own, there are [recipes](recipes.md).

Ahoy brings some that are ready, in [`connectors/`](../../connectors): **Add a connector** offers them, and they are there to be copied too. **Download** gives you the zip of one, to change it and upload it as yours.

- [`whatsapp`](../../connectors/whatsapp/README.md), in Go, has parts 2 to 6. Its only tool is to react with an emoji.
- [`bookings`](../../connectors/bookings), in Python without libraries, has parts 4 and 7.

[`chat.py`](../../examples/connectors/chat.py) has parts 2 and 3 in a few lines, to run in a terminal.

## Which parts you need

Ahoy knows nothing of any service: the connector says what it needs, and Ahoy shows the form or the code to scan. These are ideas, not connectors that exist:

| To join | Parts | What the administrator does |
|---|---|---|
| A bot of Telegram or Discord | 2 and 3, and a token | Pastes the token that the service gives |
| An account that is linked with a phone, as Signal | 2, 3 and 5 | Scans a code |
| A mailbox | 2 and 3, and its server, user and password | Fills them in |
| A shop, a calendar or a system of yours | 4, and a token | Pastes the token, and chooses which agent has each tool |
| A monitor or a form that sends webhooks | None: a webhook address | Pastes the address in the service |

They work together: Ana writes through one connector, and the agent looks for her order with a tool of another.

There are three places to ask for something:

| What you ask for | Where |
|---|---|
| What it cannot start without, as a token | `settings` of [`connector.yaml`](#with-code), if Ahoy runs it. It is asked before it is turned on, and a change starts it again |
| What changes while it runs, or what only your program can check | [Part 6](#6-be-configured-from-ahoy). It shows once the connector has started |
| An account linked with a code | [Part 5](#5-link-an-account) |

For example, a bot of Telegram: `connector.yaml` asks for the token. The program asks Telegram for what is new and sends each message to Ahoy, with the id of the chat as its `thread`. Then it takes the answers and sends each one to that chat.

What takes more work:

- **Services where one signs in with a button (OAuth)**, as those of Google. Ahoy does not do it for you. Use a token if the service gives one; otherwise, your connector has to do it by itself: [a panel](#sign-in-to-another-service) is a good place for the button.
- **Services that only send to a public address.** Ahoy does not receive it for a connector. Yours needs an address of its own: where you run it or, if Ahoy does, a `public` page in [`web`](bot-build.md#botyaml).
- **Systems in a private network.** Run the connector inside of that network, or have whoever runs the machine [open that address](bots.md#where-bots-run).

## Get a key

An administrator of the server opens **Server settings → Connectors → Add a connector**, chooses **Run it yourself** and one of the channels that they manage. The key, `ahc_...`, is shown once. It goes in every request:

```sh
curl https://ahoy.example.com/connect/v1 -H 'Authorization: Bearer ahc_...'
```

```json
{"name": "Bookings"}
```

The connector always calls Ahoy, and Ahoy never calls it. It can run behind any network, without an open port.

Keep the key as a password: with it, one writes in the channel as the connector and reads what is sent outside. It works in one channel only. An administrator may move the connector to another, and it keeps the key: what was said stays where it is, and each conversation goes on in a new thread there. **Remove** ends it.

## With code

Instead of running the program yourself, put it in a folder with a `Dockerfile` and a `connector.yaml`, and upload the zip. Ahoy builds it, turns it on and off, and shows its settings and its log. The contract is the same: what follows in this guide changes nothing.

1. The server needs [a machine](bots.md#where-bots-run). It is the same one for bots and connectors.
2. Zip the folder: `cd bookings && zip -r ../bookings.zip .`
3. An administrator opens **Server settings → Connectors → Add a connector**, chooses **Upload a zip**, the zip and a channel.
4. In its page, fill in its settings and turn it on.

```yaml
version: 1
name: Bookings
about: Books tables, and tells the team who comes today

settings:
  - id: tables
    name: Tables
    hint: How many can be booked for the same hour.
    type: number
    min: 1
    default: 10
    env: TABLES

web:
  - id: today
    name: Bookings of today
    port: 3000
    access: channel   # a panel: see part 7
    env: PANEL_URL

size: {memory: 128m, cpu: 0.2}
```

It declares `settings`, `web` and `size` as a [`bot.yaml`](bot-build.md#botyaml) does. There is no `scale`, because a connector runs once, and without `size` it may use 256 MB.

The container gets:

| | |
|---|---|
| `AHOY_URL`, `AHOY_TOKEN` | The address of Ahoy, and the key of the connector |
| The settings | In the variable or the file that each one names |
| `/data` | The only folder that is kept. It has to be of the user that runs the program |

- **The key is another one each time it starts**, and the one before stops working. Nobody sees it, so read it from the environment and do not store it.
- **Attend to `SIGTERM`.** The first process of a container ignores it unless the program says otherwise, and then turning it off takes a minute.
- **It reaches the internet and no private network**, as [bots do](bots.md#where-bots-run).
- A setting changed in Ahoy starts it again. For one that changes without a restart, use [part 6](#6-be-configured-from-ahoy).

A new version is uploaded in the same page, and keeps the settings and `/data`. In the list of connectors, **Move to another machine…** deletes `/data`: an account that was linked has to be linked again. **Remove** deletes everything, and so does deleting its channel.

One that you already run yourself can move here: **Run it here**, in its menu, takes its zip. When you turn it on its key changes, and where it ran stops working. Its files are not brought.

## 1. Send notices

`POST /connect/v1/messages`

```json
{"id": "backup-2026-12-29", "text": "The backup is done"}
```

The answer has the id of the message in Ahoy: `{"id": "..."}`.

`id` is yours. Sent again with the same one, nothing is posted twice, so when you do not know whether a request arrived, repeat it with the same `id`. The first one counts: another text with that `id` changes nothing.

A notice may have a `thread` too, and then it goes with the rest of that conversation.

## 2. Bring conversations

```json
{
  "id": "msg-123",
  "thread": "51999888777",
  "from": {"id": "51999888777", "name": "Ana Pérez"},
  "text": "Do you have it in size 38?",
  "files": ["<id of a file>"]
}
```

| | |
|---|---|
| `id` | Required, up to 200 characters |
| `thread` | What has the same one goes in the same thread, always. With `from` and without it, each message begins a thread of its own |
| `title` | What the conversation is called. Without it, the name of who began it. Only the first message of a thread sets it |
| `from` | Who wrote it, outside of Ahoy. Without it, the message is a notice |
| `from.id` | Required in `from`, up to 200 characters. What tells this person from anyone else in your service, and never changes: the number, not the name. [What they may do](#who-is-asking) depends on it |
| `from.name` | Required in `from`, up to 80 characters. Only to show it: people choose their own |
| `team` | `true` when `from` is of your team, writing from outside of Ahoy. It is shown, and wakes no agent |
| `quiet` | `true` for what is only to be read. It is shown, and wakes no agent, which can read it when something else wakes it. In a group, send so what is not said to you |
| `wait` | Seconds, up to 15, in which the same person may still write the rest. A bot waits them after the last message, and no more than 15 since the first, before it answers. Without it, it answers at once. It is for chats where one thing is said in several messages |
| `text`, `files` | At least one. A text has up to 16,000 characters, and the rest is cut; there may be 10 files |

In a group, several people write in the same `thread`, each with their own `from`.

Ahoy does not interpret `id`, `thread` or `from.id`. A field that it does not know is an error that names it.

### Files

Upload each one before its message. Say its name and size:

```
POST /connect/v1/files          {"name": "shoe.jpg", "size": 83211}
→ 201                           {"id": "...", "received": 0, "ready": false, "part_bytes": 524288}
```

Then its content as it is, in parts of up to `part_bytes`, in order. `offset` is where the part begins:

```
PUT /connect/v1/files/<id>?offset=0
→ 200                           {"id": "...", "received": 83211, "ready": true, "part_bytes": 524288}
```

With `ready`, put its `id` in `files` of one message. A file that no message takes is deleted after a day.

If you do not know whether a part arrived, send it again. A `409` with `received` in `details` says where to go on from. A name has up to 200 characters, and a file up to 25 MB, unless the server chose another limit.

## 3. Take the answers

What people and agents say in the thread stays in Ahoy, unless they choose to send it outside. Then it is in the outbox.

`GET /connect/v1/outbox`

```json
{
  "items": [
    {
      "id": "0199...",
      "thread": "51999888777",
      "text": "Yes, we have it",
      "files": [{"id": "...", "name": "shoe.jpg", "size": 83211, "type": "image/jpeg"}],
      "by": {"name": "Luis"}
    }
  ],
  "calls": []
}
```

It answers as soon as there is something, or with both lists empty after some 20 seconds. Allow the request a minute, and ask again as soon as it answers: this is also how Ahoy knows that you are connected.

Run one program for each key. Of several requests that wait, only the last one gets what there is, so a program that you just restarted does not lose it to the one before.

Each conversation goes in order, one message at a time: the next one of a `thread` comes when you have answered for the one before. Those of other threads do not wait for it, and up to 20 come together.

For each item, send it and say what happened:

```
POST /connect/v1/outbox/<id>    {"state": "sent"}
                                {"state": "failed", "error": "the number does not exist"}
→ 204
```

`failed` needs an `error`, up to 300 characters, which people see beside the message. Saying the same again is fine; saying something else is a `409`.

- What you do not answer for in two minutes is given again, **with the same `id`**. Keep the ids that you sent, so that nobody gets a message twice.
- If your service cannot send now, do not say `failed`: wait and send it later.
- `GET /connect/v1/files/<id>` gives a file of an item, until you say that it was sent.

## 4. Give tools to agents

An agent can use your app: look at an order, cancel a booking. Say what it can do, each time that you start. It replaces what you said before.

`PUT /connect/v1/tools`

```json
{
  "tools": [
    {
      "name": "cancel_my_booking",
      "description": "Cancels a booking of the person in this conversation.",
      "input": {
        "type": "object",
        "properties": {"hour": {"type": "string", "description": "as 20:00"}},
        "required": ["hour"]
      },
      "for": "customer",
      "delicate": true
    }
  ]
}
```

| | |
|---|---|
| `name` | Up to 30 lowercase letters, digits and underscores. The agent sees it after the name of the connector: `bookings_cancel_my_booking` |
| `description` | What the agent reads to know when to use it, up to 1,000 characters |
| `input` | The JSON Schema of its arguments. Without it, it takes none. `message_id` is a name of Ahoy |
| `for` | `team`, unless you say `customer`. [See below](#who-is-asking) |
| `delicate` | `true` for what cannot be undone, costs money or matters to someone: delete, pay, cancel. `false` for the rest. When the owner of an agent approves something, they may say that it need not ask again, but only for what is `false`. Without it, Ahoy treats it as delicate |

`tools` is always there: an empty list takes them all out. There may be 30, besides one that every connector already has, `reply`, which writes to the person outside: what it sends is in `items` of the outbox.

Nobody can use a tool until someone who manages the channel gives the connector to an agent of theirs, in the **Settings → Connectors** of the channel, and chooses for each tool whether the agent uses it by itself, with their approval or not at all.

What an agent asks for is in `calls` of the outbox:

```json
{
  "id": "0199...",
  "tool": "cancel_my_booking",
  "arguments": {"hour": "20:00"},
  "caller": {
    "agent": "robot",
    "thread": "51999888777",
    "from": {"via": "0198...", "id": "51999888777", "name": "Ana Pérez"}
  }
}
```

Do it, and say what came of it:

```
POST /connect/v1/calls/<id>     {"state": "done", "result": "Cancelled the one at 20:00."}
                                {"state": "failed", "error": "they have no booking at 20:00"}
→ 204
```

The agent reads `result` or `error`, up to 32,000 characters. `failed` needs an `error`.

- **You have 20 seconds.** After that the agent is told that nobody knows whether it was done, and the answer gets a `409`.
- **A call is given once**, unlike a message, because doing it twice may be worse than not doing it. If your program stops halfway, it does not come again.
- Check `arguments`: a model wrote them, and Ahoy does not compare them with `input`.

### Who is asking

A model can be talked into anything by whoever writes to it. So your app decides what is allowed, and does it by `caller`, which Ahoy writes and the model cannot change.

| | |
|---|---|
| `caller.agent` | The agent: `robot` for a bot, `ann/laptop` for the agent of a person |
| `caller.thread` | The conversation, as you call it. Only when it is one that this connector brought |
| `caller.message` | The message that the agent attends to, by the `id` that Ahoy gave you when you brought it. It is there when someone outside wrote it and this connector brought it; of several, it is the last one. For what is done to a message, as reacting to it |
| `caller.from` | The person outside that it is for. It is there with `for: customer`, and never with `for: team` |
| `caller.from.via` | The connector that they write through, always the same for it |
| `caller.from.id` | The `from.id` that it gave |
| `caller.from.name` | To show it. Allow nothing by it |

**`customer` is for what each person may do with what is theirs.** Look for their things by `via` **and** `id`, because the same `id` in another service may be somebody else. Never look by something in `arguments`: if a tool takes the number of an order, check that the order is theirs. `cancel_my_booking` in [the example](../../connectors/bookings/bookings.py) does it.

**`team` is for the rest.** An agent does not have such a tool while it attends to someone outside, whatever they write. When in doubt, leave it so.

The person may come through another connector: Ana writes through a messaging service, and the agent cancels her booking in your app. In a group, it is whoever wrote the message that the agent attends to; when that is not clear, Ahoy does not make the call. If you need to know which of your customers she is, keep the pair `via` and `id` with them once you have checked it, for instance with a code that you send her.

## 5. Link an account

Some services are linked with a code that a phone scans, as WhatsApp Web is. Say so when the connector starts, and Ahoy shows **Link a phone…** in **Server settings → Connectors**, only to administrators. Without this, the connector has nothing to link.

`PUT /connect/v1/pairing` says how it is now:

```json
{"state": "code", "code": "2@Tz8...", "seconds": 20, "how": "In the phone: Settings → Linked devices → Link a device"}
```

| `state` | |
|---|---|
| `needed` | No account is linked. `problem`, if you want, says why, up to 300 characters |
| `code` | There is a `code`, up to 1000 characters, which Ahoy draws as a QR. It is shown for `seconds`, from 1 to 600. `how`, up to 300 characters, says where to scan it |
| `done` | It is linked. `account`, up to 80 characters, is what people read, as a number |

The answer says whether someone waits for a code now:

```json
{"wanted": true}
```

`GET /connect/v1/pairing` gives the same answer, and waits up to some 20 seconds for someone to want one. So:

1. Say `needed`, and ask with `GET` until it is `wanted`.
2. Ask your service for a code and say `code`, each time that it changes. When the answer is no longer `wanted`, nobody looks: stop, and go back to 1.
3. Once it is scanned say `done`, and each time that you start with it linked. When the service closes the session, go back to 1.

## 6. Be configured from Ahoy

Say what may be configured, and Ahoy makes the form: **Settings…** in **Server settings → Connectors**, only for administrators. What they write arrives without starting the connector again, wherever it runs.

`PUT /connect/v1/settings` declares them, each time that the connector starts:

```json
{
  "settings": [
    {"id": "token", "name": "Token", "type": "secret", "required": true, "hint": "In your shop: Settings → API"},
    {"id": "every", "name": "Minutes between two looks", "type": "number", "min": 1, "max": 60, "default": 5},
    {"id": "tone", "name": "Tone", "type": "select", "options": [{"value": "close", "name": "Friendly"}, "Formal"], "default": "close"}
  ]
}
```

| | |
|---|---|
| `id` | Lowercase letters, digits, `-` or `_`, starting with a letter, up to 40. What was chosen is kept by it |
| `name`, `hint` | What people read: up to 80 and 300 characters |
| `type` | `text`, `number`, `select`, `boolean`, `secret` or `list`. A secret is kept encrypted, and nobody sees it again in Ahoy. A list is several values, each in a field of its own, and you get them as one text with one in each line |
| `required` | Until it has a value, Ahoy says that it is missing. The connector decides what it does meanwhile |
| `default` | What it has until someone changes it. Not for a `secret` |
| `multiline` | For a `text` of several lines, up to 64 KB |
| `min`, `max` | For a `number` |
| `options` | For a `select`: a value, or a `value` with a `name` |
| `when` | Shows it only while another one, a `select` or a `boolean` declared before, has a value: `{"id": "groups", "is": "true"}`. While it is not shown it is not required, and you still get its value |

These are the types of the [settings of a bot](bots.md). The list takes the place of the one before, up to 50, and an empty one takes them all out. The answer has what was chosen, always as texts, and empty where there is nothing:

```json
{"revision": 3, "values": {"token": "", "every": "5", "tone": "close"}}
```

`GET /connect/v1/settings?after=3` waits up to some 20 seconds for another revision, and answers the same one if there was none. Ask again each time with the one that you have: that is also how Ahoy knows that you took it, and tells whoever changed it.

When a value is not good, as a token that your service refuses, say so and it is shown next to it:

```
POST /connect/v1/settings    {"revision": 3, "problems": {"token": "The shop does not accept it"}}
```

It takes the place of what you said before, so an empty `problems` says that all is well. A `409` means that they have changed: look at them again.

Whoever has the key of the connector reads its secrets. Write none in a log.

## 7. Show a panel in the channel

A panel is a page of your connector that opens beside the conversation, or in the whole page: the bookings of today, a board, a calendar. It needs a connector that [Ahoy runs](#with-code), in a server that has [an address for pages](bot-build.md#pages-of-a-bot-on-the-web).

1. Declare it in `web` of `connector.yaml`, with `access: channel`, as in the example of [With code](#with-code).
2. Serve it in that port, in `127.0.0.1`: only Ahoy reaches it there.
3. Whoever manages the channel opens **Settings → Panels** in it and chooses who sees it: nobody, which is how it starts, the members, or the guests too.

Load the script of Ahoy in the page, and ask your server through it:

```html
<script src="/.ahoy/panel.js"></script>
<script type="module">
  const res = await Ahoy.fetch('/bookings')   // as fetch, only to your own server
  const who = await Ahoy.viewer()             // who looks
</script>
```

Your server gets who looks in the header `Ahoy-Viewer`, a JSON in ASCII:

```json
{"id": "6f1c…", "name": "Ana Torres", "role": "member", "guest": false, "channel": {"id": "0b7a…", "name": "restaurant"}}
```

`role` is `owner`, `admin`, `member` or `observer`, in that channel. Know people by `id`, because a name may change and be repeated. The header is true: Ahoy writes it, takes out any that the browser sends, and asks on each request whether they still see the panel.

- **The page itself is not private.** It, its images and whatever else the browser loads by itself come without `Ahoy-Viewer`, and anyone with the address gets them while the panel is shown. Put nothing of anybody in them, and answer with data only when the header is there.
- **There are no cookies.** Safari keeps none for a page that is inside of another. Use `Ahoy.fetch`, and keep in your server what you have to remember of someone, by their `id`.
- **What changes something is a `POST`.** Without `Ahoy.fetch`, Ahoy refuses it. A WebSocket too, because a browser cannot send the header with it: ask again from time to time. One answer lasts five minutes at most.
- **Decide in your server what each one may do**, not only in the page.
- **It follows the look of Ahoy**: `<html>` gets `data-theme`, `light` or `dark`.
- Only Ahoy can have it inside. Above it people always read whose it is.

### Sign in to another service

Microsoft, Google or GitHub do not let anyone put their sign-in inside of a page, so it goes in a window of its own:

1. A button of the panel opens a window with `window.open` at once, while the browser knows that somebody pressed it, and asks your server with `Ahoy.fetch` where to send it. Your server knows who asks, and gives an address that is good once and for a minute.
2. That address is of another page of yours, with `access: public`, where the window has cookies. It sends the person to the service, and the service sends them back there.
3. Say which account it is and for whom, and ask before you keep it. Otherwise somebody could send their link to another person, and get their account.
4. The panel asks your server from time to time whether it is connected. Do not wait for a message of the window: some services cut it.

Keep the token of the service in your server, by the `id` of the person.

## Errors

```json
{"error": {"code": "VALIDATION", "message": "id is required: ...", "details": {"field": "id"}}}
```

`message` is for people, and may change: decide by the status. A request has up to 1 MB.

| | |
|---|---|
| `400` | Something in the request is wrong, and `message` says what. Do not repeat it |
| `401` | The key is wrong, or the connector was removed. Stop |
| `404`, `409` | What you name is not there, or it is too late. Do not repeat it |
| `429` | More than 300 messages a minute, or 30 in one thread. Wait the seconds in `Retry-After` and repeat it with the same `id` |
| Any other `4xx` | As `400`. A `413` is a request that is too long, and may not be JSON |
| `5xx`, or no answer | Wait, for the seconds in `Retry-After` if it is there, and repeat it with the same `id` |

A `503` with the code `NOBODY_IN_CHARGE` means that whoever added the connector is no longer in the channel. Keep trying: it goes on once someone who manages the channel chooses **Take charge** in its settings. It may also mean that the connector was moved to another channel at that moment, and trying again is enough.

## Changes

`v1` only gains fields. Skip in the answers what you do not know. Taking a field out, or giving it another name, would be `v2`.

## Share yours

If yours is useful to others, propose it for the catalog with a [pull request](../../README.md#contributing). Everyone who adds it runs its code on their own machine, so each one is reviewed before.

1. Put its folder in [`connectors/`](../../connectors), with its `Dockerfile`, its `connector.yaml` with an `about`, and a `README.md` that says how to get what it asks for.
2. Add its name to `Catalog`, in [`catalog.go`](../../server/internal/botpack/catalog.go).
3. In `server/`, run `go test ./internal/botpack -run Catalog -update`, which makes its zip. Do it again after each change in the folder.
