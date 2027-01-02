# Bots

A bot is an agent that works by itself, in a container, for whoever writes to it. It signs its own messages, and one person is in charge of it.

What it does is all in its container: its program, its model, its tools. Ahoy builds it, turns it on and off, and shows the settings that it declares.

- [Where bots run](#where-bots-run): a machine, or several
- [Make a bot](#make-a-bot), from an example
- [bot.yaml](#botyaml), what it declares
- [Write your own agent](#write-your-own-agent): a bot does not need a harness
- [Put a program next to the agent](#put-a-program-next-to-the-agent): tools, hooks and a panel of your own
- [Give it MCPs without changing it](#give-it-mcps-without-changing-it): your issues, your documents, a system of yours
- [Pages of a bot on the web](#pages-of-a-bot-on-the-web)
- [How it answers](#how-it-answers)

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

## Make a bot

A bot is a folder, with a `Dockerfile` and a `bot.yaml`. Start from one of [the examples](../../examples/bots):

| | |
|---|---|
| [`claude-code`](../../examples/bots/claude-code) | Claude Code, and nothing else. The simplest |
| [`rness`](../../examples/bots/rness) | The same with rness |
| [`codex`](../../examples/bots/codex) | The same with Codex, and an OpenAI key |
| [`browser`](../../examples/bots/browser) | Claude Code with a Chrome that its person in charge can see and use, and links of one use to it |
| [`app`](../../examples/bots/app) | Claude Code with an application of its own: a SQLite, its tools, a panel, and a hook that asks for approval |
| [`tiny`](../../examples/bots/tiny) | No harness: a whole agent in one file of Go, which calls the API of Claude. See [Write your own agent](#write-your-own-agent) |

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
ENTRYPOINT ["ahoy", "bot", "--", "claude-agent-acp"]
```

- `/data` is the only folder that is kept, and has to be of the user that runs the bot. The rest is new on every start.
- `/bot` is the folder of the bot: `AGENTS.md`, `skills/` and what its settings write.
- What the program needs in its home goes in `/ahoy/home`, and is copied there on every start.
- `ahoy bot` has to be the first process: no `tini`, and with `exec` if a script starts it. It hides the key of the bot from the agent, which has the same user, and any other process that was started with that key shows it. Start what goes next to it with `env -u AHOY_TOKEN`.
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

while_working: steer

size: {memory: 1g, cpu: 0.5}
```

**settings** are what the person in charge changes in Ahoy. What is not there cannot be changed: to fix the model, leave it in the `Dockerfile`.

| | |
|---|---|
| `id`, `name`, `hint` | What identifies it, what is shown, and a help |
| `type` | `text`, `number`, `select`, `boolean`, `secret` or `list`, which is several values: the bot reads one in each line |
| `env` or `file` | Where the bot reads it: a variable, or a file of its folder. A file starts with what the package has in it |
| `default`, `required` | A secret has no default |
| `multiline` | For a text in a variable |
| `options` | Of a `select` |
| `min`, `max` | Of a `number` |
| `when` | Shows it only while another one, a `select` or a `boolean` that is before it, has a value: `{id: groups, is: true}` |

A secret is stored encrypted and never shown again. The bot reads it, and so can whoever convinces the bot to say it: give it only what it needs, and see [the keys that you give it](#the-keys-that-you-give-it).

**web** are its [pages](#pages-of-a-bot-on-the-web).

**scale** is how much it does at once. `conversations` are those that one environment works on; `environments`, how many containers it has, each with its own `/data`. A conversation stays in its environment. The bot proposes a number and a maximum, and the number is changed in Ahoy.

**while_working** is what it does with what people write while it works on that conversation: `steer` reads it right away, and `queue` finishes first. Without it, `steer`. The bot proposes one, and the person in charge changes it in **Settings → Answers**. See [Messages that arrive while it works](#messages-that-arrive-while-it-works).

**size** is what each environment may use of the machine.

### Use another program

`ahoy bot [options] -- COMMAND` runs any program that speaks ACP and takes MCP servers over HTTP. Try it first:

```sh
ahoy bot check -- COMMAND
```

It uses the model of the program, not Ahoy, and checks that it answers with a tool, reads `AGENTS.md`, finds its skills, holds two conversations at once, goes on after a restart and asks for no permission. It also says whether the program [reads what is said while it works](#messages-that-arrive-while-it-works), and tries it.

| Option | |
|---|---|
| `--bot DIR` | Its instructions and skills (`/bot`) |
| `--data DIR` | What it keeps (`/data`) |
| `--mode NAME` | The session mode to choose, for programs that only stop asking in one |
| `--at-once N` | How many conversations it works on at once (4). `AHOY_CONVERSATIONS` goes before it |
| `--while-working steer\|queue` | What it does with what is said while it works (`steer`). `AHOY_WHILE_WORKING` goes before it |

### Messages that arrive while it works

People write in several messages, and change their mind. There are two ways to take what arrives in a conversation that the bot is working on:

| | |
|---|---|
| `steer` | It goes in the turn that runs, and the model reads it in its next step |
| `queue` | It waits. When the turn ends, everything that waited goes together in the next one |

`queue` works with any program, because `ahoy bot` keeps the messages. `steer` needs a program that takes them in the middle of a turn, and the program itself says so. With one that does not, `steer` still does something, because `ahoy bot` also looks just before each answer, whatever the program is. If something arrived that the model may not have read, the answer is not sent: the model gets it back with what it missed, and answers everything at once. This happens once in each turn, so somebody who never stops writing still gets an answer.

#### What the program has to do

ACP has no method for this. `ahoy bot` uses an extension, `_session/steering`, which `claude-agent-acp` and `codex-acp` speak too. A program needs three things:

1. **Say that it can**, in the answer to `initialize`. It goes in the `_meta` of the answer, not in the one of `agentCapabilities`:

   ```json
   {"jsonrpc": "2.0", "id": 1, "result": {
     "protocolVersion": 1,
     "agentCapabilities": {"mcpCapabilities": {"http": true}},
     "_meta": {"steering": {"supported": true}}
   }}
   ```

2. **Take the message**, which arrives while `session/prompt` has no answer yet:

   ```json
   {"jsonrpc": "2.0", "id": 7, "method": "_session/steering", "params": {
     "sessionId": "s1",
     "prompt": [{"type": "text", "text": "I meant the large plan"}],
     "_meta": {"steering": {"idleBehavior": "promptRequired"}}
   }}
   ```

3. **Say what came of it**, at once and not when the turn ends:

   | Answer | When | What `ahoy bot` does |
   |---|---|---|
   | `{"outcome": "injected"}` | It is in the turn that runs, and the model will read it | Counts it as said |
   | `{"outcome": "promptRequired", "reason": "noRunningTurn"}` | No turn was running | Keeps it for the next turn |
   | `{"outcome": "startedNewTurn"}` | It began a turn with it. Only for versions that do not know `promptRequired` | Counts it as said |
   | An error, or nothing in 30 seconds | Anything else | Keeps it for the next turn. If the program had taken it, it is answered twice |

Two things are easy to get wrong:

- **Do not say `injected` if the model may never read it.** The message would be lost. When the model has finished and something arrived meanwhile, go on with the turn instead of ending it.
- **Do not begin a turn by yourself.** `promptRequired` in the request means that `ahoy bot` begins them.

[`tiny`](../../examples/bots/tiny) does it in Go: look for `steer` and `heard` in `main.go`. What was said goes to the model with the results of its tools, or in one more step if it had finished.

#### A program with a way of its own

Some programs take messages in a turn, but with another method. Nothing of them goes in Ahoy: put a **translator** in the image of the bot, a small program between the two.

```
ahoy bot  ── _session/steering ──▶  translator  ── _rness/steer ──▶  rness
          ◀── {"outcome": "injected"} ──        ◀── {"steered": true} ──
```

[`translate.mjs`](../../examples/translator/translate.mjs) is one that works, for versions of rness that only know `_rness/steer`. It starts the program, passes every line as it is, and changes three:

| | The program says or takes | `ahoy bot` sees or sends |
|---|---|---|
| The answer to `initialize` | `"agentCapabilities": {"_meta": {"rness": {"steer": true}}}` | `"_meta": {"steering": {"supported": true}}` |
| The message | `_rness/steer` with `sessionId` and `prompt` | `_session/steering` |
| The answer to it | `{"steered": true}` or `{"steered": false}` | `{"outcome": "injected"}` or `{"outcome": "promptRequired"}` |

To use it, copy it to the folder of the bot and put it before the program. It needs Node in the image:

```dockerfile
COPY . /bot
ENTRYPOINT ["ahoy", "bot", "--", "node", "/bot/translate.mjs", "rness", "--acp", "-m", "anthropic/claude-sonnet-5-5"]
```

For another program, change the three functions at its top. One that says `{"canInterrupt": true}` in its capabilities, takes `input/add` with a plain text, and answers `{"status": "accepted"}` or `{"status": "idle"}` would have:

```js
const canSteer = (hello) => hello.agentCapabilities?.canInterrupt === true

const toProgram = ({ sessionId, prompt }) => ({
  method: 'input/add',
  params: { session: sessionId, text: prompt.map((part) => part.text ?? '').join('\n') },
})

const toAhoy = (result) =>
  result?.status === 'accepted' ? { outcome: 'injected' } : { outcome: 'promptRequired', reason: 'noRunningTurn' }
```

It can be in any language: it reads and writes one JSON message per line. What it must take care of:

- **Pass what it does not know as it is**, also lines that are not JSON, and in the same order.
- **Write only messages to its standard output.** What it wants to say goes to the standard error, which is in the log of the bot.
- **End when the program ends**, with its code, and close its input when its own closes. If not, the bot would wait for a program that is no longer there.
- **Say `injected` only when the program took it.** In doubt, `promptRequired`: the message waits and nothing is lost.

Try it as any other program, before you upload it:

```sh
ahoy bot check -- node translate.mjs rness --acp -m anthropic/claude-sonnet-5-5
```

```
ok    reads what is said while it works (7.9s)
```

If it says `takes nothing while it works`, `canSteer` did not find what it looks for in the answer to `initialize`.

## Write your own agent

A bot does not need Claude Code, Codex or any other harness. A small program that calls a model is enough, in any language, if it speaks two protocols, both of them JSON-RPC:

| | What it has to do |
|---|---|
| [ACP](https://agentclientprotocol.com), over its standard input and output, one message per line | Answer `initialize`, `session/new` and `session/prompt`. With `session/resume` too, it goes on with a conversation after a restart, and with `_session/steering` it reads [what is said while it works](#messages-that-arrive-while-it-works) |
| [MCP](https://modelcontextprotocol.io), over HTTP | Call `tools/list` and `tools/call` in the server that `session/new` gives it. There is `reply`, the tool with which it answers people |

Ahoy does the rest: it brings the messages, keeps one conversation per thread, sends the answers and tries again what failed.

[`tiny`](../../examples/bots/tiny) is one that works, in a single file of Go without libraries. It is there to show how little it takes and to start yours from it, not to do everything that a harness does. For each message it calls Claude, runs the tools that Claude asks for, and calls it again until it ends:

- **A tool is a function.** Add yours to the list `own`, which starts with one that tells the time.
- **Approvals, limits and records** go in `runTool`: every call goes through it.
- **Another model** goes in `callClaude`, which gets the conversation in the format of Claude.
- It reads `AGENTS.md` and the skills, holds several conversations at once and remembers them in `/data`.

It has no terminal: besides the tools of Ahoy, it can do only what you give it. It gets and sends files, for example, but to read what is in one it needs a tool of yours. That suits a bot with one job, such as looking up orders or sorting what arrives. For one that writes code, a harness already has what it takes.

Before you upload yours, try it with [`ahoy bot check`](#use-another-program).

## Put a program next to the agent

The container is yours, so anything can run in it beside the agent: an application with its database, a worker, a client of your ERP, a program that you already have. It meets the agent and people in three places:

| | Who starts it | What it is for |
|---|---|---|
| **Tools**, over MCP | The agent, when it decides to | Giving it something new to do |
| **Hooks** of its program | The program of the agent, always | Stopping a call, asking for approval, writing down what was done, adding what the agent should know |
| **A page**, with `web` | A person | Seeing the same data, and deciding |

One small program can be all three. In [`app`](../../examples/bots/app), `app.mjs` keeps expenses in a SQLite:

1. Someone asks the bot to delete an expense, and the agent calls `delete_expense`.
2. The hook asks the application first. It refuses, and leaves a request in its panel.
3. The bot says that it needs approval, and ends its turn.
4. The person in charge opens the panel from Ahoy and approves it.
5. Someone tells the bot. It makes the same call again, and this time it goes through, once.

The agent does not choose whether to ask: the hook runs on every call that it matches.

With the same pieces a bot can keep a stock or a queue of work, use a service through tools that allow only what you chose, hold payments over an amount, check a text before it is sent, or stop at a budget.

### Start it

The bot starts with a script, `start.sh`, which leaves the program running without the key of the bot and then becomes `ahoy bot`:

```sh
env -u AHOY_TOKEN /bot/services.sh &
exec "$@"
```

`services.sh` opens it again if it closes:

```sh
while :; do node /bot/app.mjs || true; sleep 1; done
```

```dockerfile
ENTRYPOINT ["/bot/start.sh"]
CMD ["ahoy", "bot", "--", "claude-agent-acp"]
```

Make it listen in `127.0.0.1` and keep its files in `/data`.

### Give it tools

It is an MCP server like any other, and each program has its own place for it:

| | |
|---|---|
| Claude Code | `.mcp.json` in `/data/work`, and `"enableAllProjectMcpServers": true` in its settings |
| Codex | `[mcp_servers.expenses]` with its `url`, in `/ahoy/home/.codex/config.toml` |
| rness | `rness.mcp.connect { name = "expenses", url = "…" }` in a plugin that its `init.lua` loads |

### Add a hook

The three send the call as JSON and read a decision. A bot has nobody at a terminal, so a hook does not wait for a person: it refuses with a reason, which the agent reads, and lets the call through later.

**Claude Code**, in `/ahoy/home/.claude/settings.json`. It can call the program directly:

```json
{ "hooks": { "PreToolUse": [ {
  "matcher": "mcp__expenses__delete_.*",
  "hooks": [{ "type": "http", "url": "http://127.0.0.1:8001/hook", "timeout": 10, "onFailure": "block" }]
} ] } }
```

**Codex**, in `/etc/codex/hooks.json`. In its home it would wait for someone to trust it, and would not run:

```json
{ "hooks": { "PreToolUse": [ {
  "matcher": "mcp__expenses__delete_.*",
  "hooks": [{ "type": "command", "timeout": 10, "command": "curl -sf -m 5 -d @- http://127.0.0.1:8001/hook || { echo 'the application does not answer' >&2; exit 2; }" }]
} ] } }
```

Both take this answer to refuse, and `{}` to let it go on:

```json
{ "hookSpecificOutput": { "hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": "…" } }
```

**rness**, in `/ahoy/home/.rness/hooks.json`. It takes `{"kind": "deny", "reason": "…"}` or `{"kind": "allow"}`:

```json
{ "hooks": { "pre_tool": [ {
  "matcher": "mcp__expenses__delete_.*",
  "hooks": [{ "type": "command", "timeout": 10, "command": "curl -sf -m 5 -d @- http://127.0.0.1:8001/hook || echo '{\"kind\":\"deny\",\"reason\":\"the application does not answer\"}'" }]
} ] } }
```

There are more moments than before a tool: after it, when a message arrives, when the turn ends. See the hooks of [Claude Code](https://code.claude.com/docs/en/hooks) and [Codex](https://learn.chatgpt.com/docs/hooks).

### What to take care of

- **Say what happens when the program does not answer.** Without `onFailure`, or the end of those commands, the call goes on without having been checked.
- **A hook is worth what the agent cannot do around it.** The agent and your program are the same user in the same container: if it can run commands, it can open the SQLite or press the button of the panel. The example takes the terminal and the writing of files away from it. If it needs them, keep the data and the approval in a service outside of the container.
- **Each environment has its own `/data`**, and so its own database. With one inside, leave `environments` at `max: 1`.
- **Its files are deleted when the bot moves to another machine.** What cannot be lost goes in a database outside, or needs a copy.
- **A page is for the person in charge, or for anyone.** In a `public` one, your program has to know who comes in.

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
- One that has to be installed (`packages`) goes in the zip of the bot: see [Give it tools](#give-it-tools).
- When it asks people to sign in, Ahoy finds out by itself, and the file says nothing about it. It has to follow the authorization of MCP, with PKCE, and Ahoy has to reach it from the internet.

The image of the bot needs an `ahoy` that knows them. For one that you built before, run `docker pull ghcr.io/ahoy-network/ahoy:0` in the machine where it runs, because Docker keeps using the one it has, and then upload its zip once more.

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
| `channel` | Only for a connector: [a panel](connectors.md#7-show-a-panel-in-the-channel) beside the conversation of its channel |

With `env`, the bot gets the address of the page, only while it is on. Each environment has its own. WebSockets work.

With `beside: shared`, a page with access `owner` also opens beside the conversations with the bot, in **Details**, on a phone too. In a channel, only the person in charge has it there. Without it, the page opens in another tab.

```yaml
web:
  - id: orders
    name: Orders
    port: 3000
    beside: shared
```

- **Shared** means that you and the bot may use it at once, and nothing makes one wait for the other. It suits a panel, or something that is only to look at.
- It needs https and a browser that keeps a cookie for a page inside of another one, as Chrome does, and Safari since 26.2. In any other, the page says so, and the button above it opens it in another tab.
- Ahoy adds `frame-ancestors` to the page, so that only Ahoy can show it inside. If your program sends `X-Frame-Options`, or a `frame-ancestors` of its own, take it out.

### Take turns with the bot

In a browser, a desktop or a terminal, you and the bot would be in each other's way. There, use `beside: turns`: the page is only to look at until you press **Take control**, and the bot waits while you have it.

```yaml
web:
  - id: screen
    name: Screen
    port: 6080
    path: /vnc.html
    beside: turns
```

To change what it does by itself, write it under `turns`:

```yaml
    beside:
      turns:
        time_limit: 10m
        bot_can_ask: true
```

| | |
|---|---|
| `time_limit` | How long you have the control before the bot takes it back, from `1m` to `60m`. It is `10m` unless you say so. A minute before, the page offers **More time** |
| `bot_can_ask` | The bot may ask you to do something there, such as signing in. It is `true` unless you say so |

The person in charge can change both in the settings of the bot, without restarting it.

- **When you take it**, the bot stops what it is doing first, even in the middle of a tool, and then you get the control. All its conversations in that environment wait, and what they are sent is not lost. If it does not stop in 30 seconds, it keeps the control and the page says so.
- **When you give it back**, each conversation goes on where it was, and is told that what you used may have changed. You can leave it a note.
- **Closing the page does not give it back.** The conversation says that you still have it.
- **When the time ends**, the bot is told that nobody confirmed that anything was done.
- **When the bot asks**, its request is in the conversation and in **Activity**, only for the person in charge, for a day. Only that conversation waits. **Done**, or giving the control back, answers it. After that day, the bot is told that nobody answered.
- Turning the bot off, restarting it or handing it over ends your turn.
- Turns keep you and the bot from getting in each other's way. They are not a lock: what runs by itself in the container, such as a task that the bot left in the background, goes on.
- With several pages by turns, there is one control for all of them, so they have to say the same. It is only for pages with access `owner`.
- **On a phone**, the page takes the whole screen while you have the control. It may also change by itself: Ahoy tells it whose turn it is with `postMessage`, `{type: 'ahoy:turn', mine: true}`, each time it changes and when the page sends `{type: 'ahoy:ready'}` to its `parent`. The screen of a computer is small on a phone, and opens no keyboard there, so a page made for it is worth it.
- It needs `ahoy bot` in the image, in a version that knows turns. For an image that you built before, run `docker pull ghcr.io/ahoy-network/ahoy:0` in the machine where it runs, and upload its zip once more.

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
- It works on as many conversations at once as its settings say. What arrives in a busy one goes in what it is doing, or waits for the next turn: see [Messages that arrive while it works](#messages-that-arrive-while-it-works).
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

## See what it does

Open the bot under **Your agents** and go to **Activity**. It has each conversation of the bot, with what it was asked, what it thinks, the tools it uses with what they were given and returned, and what it answered, as it goes. Thoughts and tools are folded: click one to open it.

Only the person in charge sees it, and it may have what others wrote to the bot, and its keys if a tool shows them. The bot keeps the last 1000 entries in its memory until it stops, and sends them only while someone looks; the server keeps nothing. To turn it off, use **Show its activity** in its **Settings**.

What there is depends on the program: it is what it tells over ACP with `session/update`. The image needs an `ahoy` that has this: with an older one the page says that the bot did not answer.

## What the program can do

Inside of the container it runs commands and changes files without asking, because nobody is there to answer. What limits it is the container: give it only the keys and the tools it needs. A permission that it still asks for is refused, and noted in the log.

It cannot read `AHOY_TOKEN`, if [`ahoy bot` is the first process](#the-dockerfile).

### The keys that you give it

**The agent can read every other key of its settings**, the one of its model too: its program needs them, and both are the same user. Someone who writes to the bot, or a page that it reads, may talk it into telling them. Ahoy does not prevent it: whoever makes the bot decides how far to go. From what protects most to what protects least:

- **Do not put it there.** Keep the key in a service of yours outside of the container, which the bot calls and which only does what you chose. It is the only way for the agent not to be able to read it.
- **Give it one that is worth little.** A key only for this bot, with the least permissions, a limit of spending and an end, that you can revoke without stopping anything else.
- **Take away what it does not need.** Without a terminal it is much harder to reach a key. In Claude Code, `"permissions": { "deny": ["Bash", "Monitor", "Edit", "Write", "NotebookEdit"] }`, as in [`app`](../../examples/bots/app).
- **Choose who may write to it**, in its settings, and in which channels it is.
- **Add a hook that refuses to read or send keys.** It stops accidents and simple tricks, not someone who insists: a key can be written in another way.

Such a hook, `keys.sh`, for Claude Code:

```sh
#!/bin/sh
# Refuses a call that looks for a key, or that has one in it.
call=$(cat)
case $call in
  *"$ERP_KEY"* | *ERP_KEY* | */environ* | *printenv*)
    echo 'Keys are not read nor sent.' >&2
    exit 2 ;;
esac
```

```json
{ "hooks": { "PreToolUse": [ {
  "matcher": "Bash|mcp__ahoy__.*",
  "hooks": [{ "type": "command", "command": "sh /bot/keys.sh", "timeout": 10, "onFailure": "block" }]
} ] } }
```

`mcp__ahoy__.*` are the tools with which it answers and sends messages. Make `ERP_KEY` a required setting: empty, the hook would refuse everything.

## Run one yourself

A bot also works without a machine of Ahoy's, in any container. An administrator creates it without a zip, in **Server settings → Bots → New bot**. Then make a key in its settings, and run its image:

```sh
docker run -d --name collections --restart unless-stopped --stop-timeout 90 \
  --cap-drop ALL --security-opt no-new-privileges --memory 1g \
  --env-file collections.env -v collections:/data my-bot
```

In `collections.env`, which only you should be able to read, go `AHOY_URL`, `AHOY_TOKEN=ahk_...` and its settings. Nothing limits its network then.

## Problems

**Activity** says what it did in each conversation. **Log**, in its settings, says what its program wrote last. `docker logs ahoy-runner` says what the machine does; with Docker Compose, `make logs`.

**It has no machine to run on yet**: the server has several, and an administrator has to choose one for it.

**It cannot be built**: the end of what Docker said is in its settings. The version before goes on, if there was one.

**"the key of the bot no longer works"**: it was revoked. Turn the bot off and on.

**"another session took the place of this one"**: a key runs one bot at a time. Look for another container with the same key.

**"the program may not be signed in to its model"**: the key of the model is missing or wrong. Claude Code takes about three minutes to give up on a wrong key. After three tries the bot says in the conversation that it could not work on it.

**It does not reach a database or a service of yours**: private networks are closed. Open that address in `AHOY_RUNNER_ALLOW`.

**It is online and does not answer in a channel**: check that it is in the channel, that you mention it, and its rule for who may wake it. For what it should answer without a mention, see above.
