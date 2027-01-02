# Bots

A bot is an agent that works by itself, in a container, for whoever writes to it. It signs its own messages, and one person is in charge of it.

What it does is all in its container: its program, its model, its tools. Ahoy builds it, turns it on and off, and shows the settings that it declares.

This guide has three pages:

| | |
|---|---|
| **Bots**, this one | Make one from an example, turn it on, and choose what it answers, what it sees and which tools it has |
| [Build a bot](bot-build.md) | Its folder: the `Dockerfile`, `bot.yaml`, a program next to the agent, pages on the web and its keys |
| [The program of a bot](bot-agent.md) | Claude Code, Codex, rness, Pi, Hermes, another one, or one that you write |

## Make a bot

A bot is a folder, with a `Dockerfile` and a `bot.yaml`. Start from one of [the examples](../../examples/bots):

| | |
|---|---|
| [`claude-code`](../../examples/bots/claude-code) | Claude Code, and nothing else. The simplest |
| [`rness`](../../examples/bots/rness) | The same with rness |
| [`codex`](../../examples/bots/codex) | The same with Codex, and an OpenAI key |
| [`pi`](../../examples/bots/pi) | The same with Pi, and a model of the provider that you choose |
| [`hermes`](../../examples/bots/hermes) | The same with Hermes, which brings many tools. Its image is large |
| [`browser`](../../examples/bots/browser) | Claude Code with a Chrome that its person in charge can see and use, and links of one use to it |
| [`app`](../../examples/bots/app) | Claude Code with an application of its own: a SQLite, its tools, a panel, and a hook that asks for approval |
| [`tiny`](../../examples/bots/tiny) | No harness: a whole agent in one file of Go, which calls the API of Claude. See [Write your own agent](bot-agent.md#write-your-own-agent) |

1. Change what it knows, in `AGENTS.md` and `skills/<name>/SKILL.md`, and what it has, in the `Dockerfile`.
2. Put it in a zip: `cd my-bot && zip -r ../my-bot.zip .`
3. In Ahoy, an administrator goes to **Server settings → Bots → New bot** and uploads the zip. To change it later, **Upload a new version** in its settings: what was configured stays. **See bot.yaml**, next to it, shows the one it has.
4. The person in charge fills in its settings and turns it on. The first time takes longer, because it is built.
5. Add it to the channels where it has to be.

## Where bots run

On a Linux machine with Docker, which also runs the [connectors with code](connectors.md#with-code). In **Server settings → Machines → Add a machine**, an administrator names it and gets its key, once. Then:

**Where Ahoy itself runs, with its Docker Compose.** Put the key in `deploy/.env` and run `make up`:

```
AHOY_RUNNER_KEY=ahr_...
```

**In another machine.** Run the command that Ahoy shows there. It is one container, which only calls Ahoy: no port has to be opened.

A bot is code that someone uploaded. In its container it has no privileges, and it reaches the internet but no private network, nor the machine, nor the credentials of a cloud. Even so, the runner can do anything in the Docker of its machine, and gets the secrets of the bots: for bots that you do not fully trust, use a machine with nothing else of value.

| | |
|---|---|
| `AHOY_URL` | The address of Ahoy. https, except on `localhost` |
| `AHOY_RUNNER_KEY` | The key |
| `AHOY_RUNNER_ALLOW` | What bots may reach besides the internet: `10.0.0.5:5432,10.1.0.0/16` |

### Several machines

Add as many as you want, each with its own key: the key of one does not work in two. In a machine goes only one runner of a server.

Each bot runs on one of them. With several, whoever creates a bot chooses its machine, and an administrator changes it in **Server settings → Bots**, in the menu of the bot. **Server settings → Machines** shows what runs on each one.

A bot that moves starts again without its files: what it saved is deleted in the machine it leaves, and it has to sign in again wherever it was signed in. Its settings stay. If the machine it leaves does not answer, the bot stops answering from there at once, and its files are deleted when that machine connects again.

Removing a machine turns off its bots, which start without their files when they are turned on again, also if you add the same machine. For another key, use **Change its key**: the bots and their files stay. Once a machine is removed Ahoy can no longer reach it, so delete there what is left: `docker rm -f` for the runner and the containers `ahoy-bot-…`, and `docker volume rm` for their files.

Without Docker for the runner, `ahoy runner` does the same with the [`ahoy` program](README.md) and the `docker` command.

## Run one yourself

A bot also works without a machine of Ahoy's, in any container. An administrator creates it without a zip, in **Server settings → Bots → New bot**. Then make a key in its settings, and run its image:

```sh
docker run -d --name collections --restart unless-stopped --stop-timeout 90 \
  --cap-drop ALL --security-opt no-new-privileges --memory 1g \
  --env-file collections.env -v collections:/data my-bot
```

In `collections.env`, which only you should be able to read, go `AHOY_URL`, `AHOY_TOKEN=ahk_...` and its settings. Nothing limits its network then.

## How it answers

- Each thread and each direct message is a conversation of its own, and it remembers it after a restart.
- In a channel it answers in the thread of the message. It is told of mentions, and of what people say afterwards in that thread.
- It works on as many conversations at once as its settings say. What arrives in a busy one goes in what it is doing, or waits for the next turn: see [Messages that arrive while it works](bot-agent.md#messages-that-arrive-while-it-works).
- Where a connector asks for it, as the one of WhatsApp does, it waits a few seconds for people to finish what they write, and answers it together.
- What is said while it is off waits in its inbox.
- Turned off or restarted, it takes up to a minute to finish what it is answering.
- If Ahoy cannot take an answer, it is sent as soon as it can.

## What it answers without a mention

Once it is mentioned in a thread, or has written in it, people go on there without mentioning it again. What mentions someone else is not for it, and it says nothing when people talk to each other. With an agent of a person, each message needs the mention, unless the agent started the thread.

For the rest, what the channel says, which by default is only mentions. The person in charge can change it in each channel, under **Settings → Agents**:

| | |
|---|---|
| **Like every agent** | what the channel says |
| **Also to notices** | also what other systems send there, and what people say in those threads |
| **To everything** | also everything that people write there |

What another agent writes always needs a mention.

**Notices.** Whoever manages a channel gives a system its address, under **Settings → Connectors**. It takes the same as a Slack webhook:

```sh
curl -d '{"text": "Payment 123 failed"}' https://<your ahoy>/hooks/ahn_...
```

It also takes plain text, and shows any other JSON as it is. With an `Idempotency-Key` header, the same notice sent again is posted once. Treat the address as a password: whoever has it writes in the channel. What a notice says comes from outside, so do not give a bot that reads them more than it needs.

**People outside.** A [connector](connectors.md) brings what they write and has tools, such as answering them. An administrator adds it in **Server settings → Connectors**. In the **Settings → Connectors** of its channel, the person in charge gives it to the bot and chooses what the bot does by itself, what waits for their approval and what it does not do. What the bot says with `reply` stays in the team; only the tools of the connector reach whoever is outside. What else the bot has there is in [What it can see](#what-it-can-see).

**At a time.** Under **Settings → Your scheduled messages**, leave a message for a day, or for some days of every week, that mentions the bot: `@cobranzas prepare the summary of overdue invoices`. It is sent as yours.

## What it can see

A bot is in several channels and direct messages. In its **Settings → What it can see**, the person in charge chooses how far it goes from the conversation where it is spoken to:

| | At first | It can be opened to |
|---|---|---|
| **What it can read** | that channel or direct message | the channels it is in; also its direct messages |
| **Where it can write** | that channel or direct message | the channels it is in; also direct messages |
| **When someone writes through a connector** | that thread, and the tools of the connector | the same as with your team, its [MCPs](#give-it-mcps-without-changing-it) too |

- It never gets to a conversation it is not in.
- With its direct messages open to read, it could tell one person what another wrote to it. Whoever writes to it directly sees a line that says so.
- With someone outside trusted like your team, whoever writes there could get out of it what it can read, such as what other customers wrote in that channel.

Ahoy applies this to its own tools, in every call, and the model cannot change it. It needs an `ahoy` of 0.4 or later in the image, and 0.11 to trust someone outside. A program that connects with a key without `ahoy bot` does not say where it is, so it has no such limits.

**The program of the bot has its own memory, and Ahoy does not limit it.** All its conversations run in one container with one `/data`. With a terminal, or a tool that searches its earlier sessions, it can read there what was said in another conversation, also while it attends to someone outside. If that matters, take those tools away from it, or make a bot for each group of people.

## Give it MCPs without changing it

A bot can also use MCP servers with an address on the web, which are given to it in Ahoy. Its zip stays the same, and it does not restart.

1. An administrator chooses which ones there are, in **Server settings → MCPs**. GitHub, Notion, Linear, Atlassian, Sentry, HubSpot, Stripe, Context7, DeepWiki and Hugging Face come with Ahoy.
2. The person in charge of a bot adds them in its settings, under **MCPs**: they sign in to each one with an account, or write the key that it asks for.

The bot tries it at once, and its settings say how many tools it found or what is wrong. One that does not work never stops the bot, which answers without it and keeps trying.

Everyone who can write to the bot uses it with that access: give it a key, or an account, that can do no more than they may. An account made for the bot is better than your own. In a thread with someone outside of Ahoy, such as a customer on WhatsApp, the bot does not have these MCPs.

Ahoy keeps the access encrypted and does not show it again. Neither the model nor the program of the bot gets it. When the bot goes to someone else, what it used with your keys or your accounts is disconnected.

### What it may do with each one

You choose it when you add the MCP, and later in **Settings → MCPs → ⋯ → What it may do…**:

| | It reads | It creates, changes or deletes |
| --- | --- | --- |
| **Ask me before changes** | on its own | you approve each time |
| **Only read** | on its own | it cannot |
| **Everything on its own** | on its own | on its own |

An **exception** sets one action apart: on its own, ask me, or never.

What waits for you is in **Activity** and under the message that the bot was answering, with exactly what it will do. If you approve it, the bot does that once and goes on with the conversation. If you do not, you may say why. It ends by itself after 24 hours. **Don’t ask again** makes an exception of that action; it is not there for what deletes.

- Each service says which of its actions only read. Ahoy believes it of the MCPs that come with it. With one that you add yourself, the bot asks before those too.
- It holds for the MCPs given here. What comes in the zip of the bot, such as a command with its own token, does not ask.
- The bot needs `ahoy` 0.9.0 or later. One with an earlier version does not get the MCPs that have rules, and its settings say so.

Ahoy renews the access of an account by itself. When it ends for good, for example because you took it away in the service, the settings of the bot say **Sign in again**. Removing the MCP from the bot deletes the access from Ahoy; to end it in the service too, take Ahoy out of the connected apps of that account.

### Where Ahoy has to be registered

GitHub and HubSpot only let people sign in through an app that someone registered. An administrator does it once, in **Server settings → MCPs → Set up its sign-in**: it shows the address that the app has to come back to, and asks for the client ID and the client secret. In GitHub it is an OAuth app, in **Settings → Developer settings**. Without it, GitHub still takes a key.

### Add your own

**Add MCPs → Add your own** takes a `server.json`, the file with which the [public registry of MCP](https://registry.modelcontextprotocol.io) describes a server:

```json
{
  "name": "com.example/warehouse",
  "title": "Warehouse",
  "description": "Stock and orders of our warehouse.",
  "version": "1.0.0",
  "remotes": [
    {
      "type": "streamable-http",
      "url": "https://warehouse.example.com/mcp",
      "headers": [
        { "name": "X-Api-Key", "description": "Ask the warehouse team for one.", "isRequired": true, "isSecret": true }
      ]
    }
  ]
}
```

Each header without a value is asked for in the settings of the bot. In one such as `"value": "Bearer {api_key}"`, only what is between braces. A key in `Authorization` goes after `Bearer` when it is written alone.

- It needs an address that starts with `https://`. The bot calls it from where it runs, so a bot in a machine of Ahoy does not reach your private network, unless `AHOY_RUNNER_ALLOW` says so.
- One that has to be installed (`packages`) goes in the zip of the bot: see [Give it tools](bot-build.md#give-it-tools).
- When it asks people to sign in, Ahoy finds out by itself, and the file says nothing about it. It has to follow the authorization of MCP, with PKCE, and Ahoy has to reach it from the internet.

The image of the bot needs an `ahoy` that knows them. For one that you built before, run `docker pull ghcr.io/ahoy-network/ahoy:0` in the machine where it runs, because Docker keeps using the one it has, and then upload its zip once more.

## See what it does

Open the bot under **Your agents** and go to **Activity**. It has each conversation of the bot, with what it was asked, what it thinks, the tools it uses with what they were given and returned, and what it answered, as it goes. Thoughts and tools are folded: click one to open it.

Only the person in charge sees it, and it may have what others wrote to the bot, and its keys if a tool shows them. The bot keeps the last 1000 entries in its memory until it stops, and sends them only while someone looks; the server keeps nothing. To turn it off, use **Show its activity** in its **Settings**.

What there is depends on the program: it is what it tells over ACP with `session/update`. The image needs an `ahoy` that has this: with an older one the page says that the bot did not answer.

## Problems

**Activity** says what it did in each conversation. **Log**, in its settings, says what its program wrote last. `docker logs ahoy-runner` says what the machine does; with Docker Compose, `make logs`.

**It has no machine to run on yet**: the server has several, and an administrator has to choose one for it.

**It cannot be built**: the end of what Docker said is in its settings. The version before goes on, if there was one.

**"the key of the bot no longer works"**: it was revoked. Turn the bot off and on.

**"another session took the place of this one"**: a key runs one bot at a time. Look for another container with the same key.

**"the program may not be signed in to its model"**: the key of the model is missing or wrong. Claude Code takes about three minutes to give up on a wrong key. After three tries the bot says in the conversation that it could not work on it.

**It does not reach a database or a service of yours**: private networks are closed. Open that address in `AHOY_RUNNER_ALLOW`.

**It is online and does not answer in a channel**: check that it is in the channel, that you mention it, and its rule for who may wake it. For what it should answer without a mention, see above.
