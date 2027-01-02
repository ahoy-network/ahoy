# Build a bot

A bot is a folder. This page says what goes in it. To make one from an example and turn it on, start with [Bots](bots.md#make-a-bot).

```
my-bot/
├── Dockerfile      what it has: its program and its tools
├── bot.yaml        its name, its settings and its size
├── AGENTS.md       what it knows, always
├── .dockerignore
└── skills/
    └── refunds/
        └── SKILL.md    what it reads only when it needs it
```

- [The Dockerfile](#the-dockerfile) and [bot.yaml](#botyaml)
- [Put a program next to the agent](#put-a-program-next-to-the-agent): tools, hooks and a panel of your own
- [Pages of a bot on the web](#pages-of-a-bot-on-the-web)
- [What the program can do](#what-the-program-can-do), and [the keys that you give it](#the-keys-that-you-give-it)

## The Dockerfile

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

## bot.yaml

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

**while_working** is what it does with what people write while it works on that conversation: `steer` reads it right away, and `queue` finishes first. Without it, `steer`. The bot proposes one, and the person in charge changes it in **Settings → Answers**. See [Messages that arrive while it works](bot-agent.md#messages-that-arrive-while-it-works).

**size** is what each environment may use of the machine.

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
| Pi | `pi.registerMcpServer('expenses', { url: '…', exposure: 'direct' })` in an extension, in `/ahoy/home/.pi/agent/extensions/` |
| Hermes | `mcp_servers: {expenses: {url: …}}`, in `/ahoy/home/.hermes/config.yaml` |

### Add a hook

Before it uses a tool, the program asks yours and reads a decision. A bot has nobody at a terminal, so a hook does not wait for a person: it refuses with a reason, which the agent reads, and lets the call through later.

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

**Hermes**, in `/ahoy/home/.hermes/config.yaml`. Without `hooks_auto_accept` it would wait for someone to accept it, and would not run. It takes `{"decision": "block", "reason": "…"}`, or `{}` to let it go on:

```yaml
hooks_auto_accept: true
hooks:
  pre_tool_call:
    - matcher: mcp__expenses__delete_.*
      command: curl -sf -m 5 -d @- http://127.0.0.1:8001/hook
      timeout: 10
      fail_closed: true
```

**Pi**, in an extension, `/ahoy/home/.pi/agent/extensions/expenses.js`. It is a function instead of a command, so the same file gives the tools and asks:

```js
export default function (pi) {
  pi.registerMcpServer('expenses', { url: 'http://127.0.0.1:8001/mcp', exposure: 'direct' })

  pi.on('tool_call', async (event) => {
    if (!event.toolName.startsWith('mcp__expenses__delete_')) return
    try {
      const answer = await fetch('http://127.0.0.1:8001/hook', {
        method: 'POST',
        body: JSON.stringify({ tool_name: event.toolName, tool_input: event.input }),
        signal: AbortSignal.timeout(10_000),
      })
      const { decision, reason } = await answer.json()
      if (decision === 'block') return { block: true, reason }
    } catch {
      return { block: true, reason: 'The application does not answer.' }
    }
  })
}
```

There are more moments than before a tool: after it, when a message arrives, when the turn ends. See the hooks of [Claude Code](https://code.claude.com/docs/en/hooks) and [Codex](https://learn.chatgpt.com/docs/hooks).

### What to take care of

- **Say what happens when the program does not answer.** Without `onFailure`, `fail_closed`, the end of those commands or the `catch`, the call goes on without having been checked.
- **A hook is worth what the agent cannot do around it.** The agent and your program are the same user in the same container: if it can run commands, it can open the SQLite or press the button of the panel. The example takes the terminal and the writing of files away from it. If it needs them, keep the data and the approval in a service outside of the container.
- **Each environment has its own `/data`**, and so its own database. With one inside, leave `environments` at `max: 1`.
- **Its files are deleted when the bot moves to another machine.** What cannot be lost goes in a database outside, or needs a copy.
- **A page is for the person in charge, or for anyone.** In a `public` one, your program has to know who comes in.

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
