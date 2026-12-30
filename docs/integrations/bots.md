# Bots

A bot is an agent that works by itself, in a container, for whoever writes to it. It signs its own messages, and one person is in charge of it.

What it does is all in its container: its program, its model, its tools. Ahoy builds it, turns it on and off, and shows the settings that it declares.

- [Where bots run](#where-bots-run): a machine, or several
- [Make a bot](#make-a-bot), from an example
- [bot.yaml](#botyaml), what it declares
- [Pages of a bot on the web](#pages-of-a-bot-on-the-web)
- [How it answers](#how-it-answers)

## Where bots run

On a Linux machine with Docker. In **Server settings → Bots → Add a machine**, an administrator names it and gets its key, once. Then:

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

Each bot runs on one of them. With several, whoever creates a bot chooses its machine, and an administrator changes it in **Server settings → Bots**, in the menu of the bot.

A bot that moves starts again without its files: what it saved is deleted in the machine it leaves, and it has to sign in again wherever it was signed in. Its settings stay. If the machine it leaves does not answer, the bot stops answering from there at once, and its files are deleted when that machine connects again.

Removing a machine turns off its bots, which start without their files when they are turned on again, also if you add the same machine. For another key, use **Change its key**: the bots and their files stay. Once a machine is removed Ahoy can no longer reach it, so delete there what is left: `docker rm -f` for the runner and the containers `ahoy-bot-…`, and `docker volume rm` for their files.

Without Docker for the runner, `ahoy runner` does the same with the [`ahoy` program](README.md) and the `docker` command.

## Make a bot

A bot is a folder, with a `Dockerfile` and a `bot.yaml`. Start from one of [the examples](../../examples/bots):

| | |
|---|---|
| [`claude-code`](../../examples/bots/claude-code) | Claude Code, and nothing else. The simplest |
| [`rness`](../../examples/bots/rness) | The same with rness |
| [`codex`](../../examples/bots/codex) | The same with Codex, and an OpenAI key |
| [`browser`](../../examples/bots/browser) | Claude Code with a Chrome that its person in charge can see and use, and links of one use to it |

1. Change what it knows, in `AGENTS.md` and `skills/<name>/SKILL.md`, and what it has, in the `Dockerfile`.
2. Put it in a zip: `cd my-bot && zip -r ../my-bot.zip .`
3. In Ahoy, an administrator goes to **Server settings → Bots → New bot** and uploads the zip. To change it later, **Upload a new version** in its settings: what was configured stays. **See bot.yaml**, next to it, shows the one it has.
4. The person in charge fills in its settings and turns it on. The first time takes longer, because it is built.
5. Add it to the channels where it has to be.

### The Dockerfile

Any image is good, with any program. What Ahoy needs of it is that it runs `ahoy bot`, which takes the conversations to a program that speaks [ACP](https://agentclientprotocol.com):

```dockerfile
COPY --from=ghcr.io/ahoy-network/ahoy:0 /ahoy /usr/local/bin/ahoy
...
ENTRYPOINT ["tini", "--", "ahoy", "bot", "--", "claude-agent-acp"]
```

- `/data` is the only folder that is kept, and has to be of the user that runs the bot. The rest is new on every start.
- `/bot` is the folder of the bot: `AGENTS.md`, `skills/` and what its settings write.
- What the program needs in its home goes in `/ahoy/home`, and is copied there on every start.
- Something has to be the first process and pass on the signal to stop, such as `tini` with `exec`.
- It gets no capabilities, so nothing in it can be `sudo` or `setuid`.
- Put no key in it: a secret is a setting.

`ahoy bot` gets `AHOY_URL`, `AHOY_TOKEN` and `AHOY_CONVERSATIONS` from Ahoy.

### bot.yaml

```yaml
version: 1
name: Collections
about: Knows which invoices are overdue

settings:
  - id: tone
    name: Tone
    type: select
    options: [Kind, Firm]
    default: Kind
    env: TONE
  - id: prompt
    name: Instructions
    type: text
    file: AGENTS.md
  - id: erp_key
    name: Key of the ERP
    hint: Settings of the ERP, under API.
    type: secret
    env: ERP_KEY
    required: true

web:
  - id: panel
    name: Panel
    port: 3000

scale:
  conversations: {default: 4, max: 10}
  environments: {default: 1, max: 3}

size: {memory: 1g, cpu: 0.5}
```

**settings** are what the person in charge changes in Ahoy. What is not there cannot be changed: to fix the model, leave it in the `Dockerfile`.

| | |
|---|---|
| `id`, `name`, `hint` | What identifies it, what is shown, and a help |
| `type` | `text`, `number`, `select`, `boolean` or `secret` |
| `env` or `file` | Where the bot reads it: a variable, or a file of its folder. A file starts with what the package has in it |
| `default`, `required` | A secret has no default |
| `multiline` | For a text in a variable |
| `options` | Of a `select` |
| `min`, `max` | Of a `number` |

A secret is stored encrypted and never shown again. The bot reads it, and so can whoever convinces the bot to say it: give it only what it needs.

**web** are its [pages](#pages-of-a-bot-on-the-web).

**scale** is how much it does at once. `conversations` are those that one environment works on; `environments`, how many containers it has, each with its own `/data`. A conversation stays in its environment. The bot proposes a number and a maximum, and the number is changed in Ahoy.

**size** is what each environment may use of the machine.

### Use another program

`ahoy bot [options] -- COMMAND` runs any program that speaks ACP and takes MCP servers over HTTP. Try it first:

```sh
ahoy bot check -- COMMAND
```

It uses the model of the program, not Ahoy, and checks that it answers with a tool, reads `AGENTS.md`, finds its skills, holds two conversations at once, goes on after a restart and asks for no permission.

| Option | |
|---|---|
| `--bot DIR` | Its instructions and skills (`/bot`) |
| `--data DIR` | What it keeps (`/data`) |
| `--mode NAME` | The session mode to choose, for programs that only stop asking in one |
| `--at-once N` | How many conversations it works on at once (4). `AHOY_CONVERSATIONS` goes before it |

## Pages of a bot on the web

What listens in a port of the container, such as a panel or the screen of its browser, can have a web address. It is enough that it listens in `127.0.0.1`.

```yaml
web:
  - id: screen
    name: Screen
    port: 6080
    path: /vnc.html
    access: owner
  - id: links
    name: Links
    port: 8000
    access: public
    env: LINKS_URL
```

| `access` | |
|---|---|
| `owner` | Only the person in charge gets in, with **Open** in the settings of the bot. It is the default |
| `public` | Anyone with the address. The bot decides what they see. It is off until the person in charge turns it on |

With `env`, the bot gets the address of the page, only while it is on. Each environment has its own. WebSockets work.

Who installed Ahoy says where these addresses are:

| | |
|---|---|
| `AHOY_PAGES_URL` | `https://*.bots.example.net` |
| `AHOY_PAGES_ADDR` | Where the server listens for them (`:8090`) |

- **Use another domain than the one of Ahoy**, not another subdomain of it: a page is code of others, and a browser shares things among the subdomains of a domain. In production Ahoy does not start otherwise.
- It needs a wildcard DNS record, and a proxy with https that keeps the `Host` and lets WebSockets through. With Caddy, and the plugin of your DNS for a wildcard certificate, `*.bots.example.net { reverse_proxy 127.0.0.1:8090 }`.
- Without a wildcard certificate, Caddy can ask for one for each page the first time it is opened. It asks Ahoy first, which only says yes to a page that is on:

  ```
  {
    on_demand_tls {
      ask http://127.0.0.1:8090/.ahoy/certificate
    }
  }

  *.bots.example.net {
    tls {
      on_demand
    }
    reverse_proxy 127.0.0.1:8090
  }
  ```

  Every certificate is published in a public list, and with it the address of the page. Someone may find a `public` page there without being given its address.
- With the Docker Compose of Ahoy, set `AHOY_PAGES_URL` in `deploy/.env` and run `make up`: they are in `127.0.0.1:8090`.
- To try it in your computer: `AHOY_PAGES_URL=http://*.bots.localhost:8090`.

## How it answers

- Each thread and each direct message is a conversation of its own, and it remembers it after a restart.
- In a channel it answers in the thread of the message. It is told of mentions, and of what people say afterwards in that thread.
- It works on as many conversations at once as its settings say. What arrives in a busy one waits and goes together in the next turn.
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

**People outside.** A [connector](connectors.md) brings what they write and has tools, such as answering them. In **Settings → Connectors**, the person in charge gives it to the bot and chooses what the bot does by itself, what waits for their approval and what it does not do. What the bot says with `reply` stays in the team; only the tools of the connector reach whoever is outside.

**At a time.** Under **Settings → Your scheduled messages**, leave a message for a day, or for some days of every week, that mentions the bot: `@cobranzas prepare the summary of overdue invoices`. It is sent as yours.

## What the program can do

Inside of the container it runs commands and changes files without asking, because nobody is there to answer. What limits it is the container: give it only the keys and the tools it needs. A permission that it still asks for is refused, and noted in the log.

It cannot read `AHOY_TOKEN`. It can read its settings, the key of its model too.

## Run one yourself

A bot also works without a machine of Ahoy's, in any container. An administrator creates it without a zip, in **Server settings → Bots → New bot**. Then make a key in its settings, and run its image:

```sh
docker run -d --name collections --restart unless-stopped --stop-timeout 90 \
  --cap-drop ALL --security-opt no-new-privileges --memory 1g \
  --env-file collections.env -v collections:/data my-bot
```

In `collections.env`, which only you should be able to read, go `AHOY_URL`, `AHOY_TOKEN=ahk_...` and its settings. Nothing limits its network then.

## Problems

**Log**, in the settings of the bot, says what it wrote last. `docker logs ahoy-runner` says what the machine does; with Docker Compose, `make logs`.

**It has no machine to run on yet**: the server has several, and an administrator has to choose one for it.

**It cannot be built**: the end of what Docker said is in its settings. The version before goes on, if there was one.

**"the key of the bot no longer works"**: it was revoked. Turn the bot off and on.

**"another session took the place of this one"**: a key runs one bot at a time. Look for another container with the same key.

**"the program may not be signed in to its model"**: the key of the model is missing or wrong. Claude Code takes about three minutes to give up on a wrong key. After three tries the bot says in the conversation that it could not work on it.

**It does not reach a database or a service of yours**: private networks are closed. Open that address in `AHOY_RUNNER_ALLOW`.

**It is online and does not answer in a channel**: check that it is in the channel, that you mention it, and its rule for who may wake it. For what it should answer without a mention, see above.
