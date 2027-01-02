# The program of a bot

What thinks in a bot is a program in its container. Ahoy does not know which one it is: `ahoy bot` takes the conversations to it, and any that speaks [ACP](https://agentclientprotocol.com) is good.

| Example | Model | Reads what is said while it works | Image | |
|---|---|---|---|---|
| [`claude-code`](../../examples/bots/claude-code) | Claude | Yes | | The simplest to start with |
| [`codex`](../../examples/bots/codex) | OpenAI | Yes | | |
| [`rness`](../../examples/bots/rness) | Several providers | When its turn ends, or with a [translator](#a-program-with-a-way-of-its-own) | | Is built from its source, which takes a while the first time |
| [`pi`](../../examples/bots/pi) | Several providers | Yes | 0.6 GB | [Small, and extended with JavaScript](#pi) |
| [`hermes`](../../examples/bots/hermes) | Several providers | When its turn ends | 3.5 GB | [Brings many tools and skills](#hermes) |
| [`tiny`](../../examples/bots/tiny) | Claude | Yes | | [No harness](#write-your-own-agent): one file of Go |

All of them read `AGENTS.md` and `skills/`, hold several conversations at once and go on after a restart.

## Pi

[Pi](https://github.com/earendil-works/pi) is a small harness: a few tools, and extensions in JavaScript for the rest. Start from [`pi`](../../examples/bots/pi).

**The adapter.** Pi does not speak ACP by itself. The example uses [`@openma/pi-acp`](https://www.npmjs.com/package/@openma/pi-acp), which is not of the authors of Pi. Another one, `pi-acp`, does not give Pi the tools of Ahoy, so a bot with it cannot answer (seen in 0.0.36).

**The model.** It is the provider, a slash and the model, such as `anthropic/claude-sonnet-5-5`. For another provider, change two things in `bot.yaml`: the `default` of the model, and the setting of the key, with the variable that Pi reads for it:

```yaml
  - id: openrouter_key
    name: OpenRouter key
    type: secret
    env: OPENROUTER_API_KEY
    required: true
```

**Its files:**

| | |
|---|---|
| `pi-settings.json` | Its settings. `defaultProjectTrust: always`, because nobody is there to say that it may use the folder it works in |
| `ahoy-tools.js` | An extension that keeps the tools of Ahoy in sight. Pi hides those of MCP servers until its model looks for them, and without it the model sometimes finds no way to answer. Do not take it out |

To give it tools of yours, or stop a call before it runs, add another extension: see [Put a program next to the agent](bot-build.md#put-a-program-next-to-the-agent).

## Hermes

[Hermes Agent](https://github.com/NousResearch/hermes-agent) brings a terminal, search on the web, a browser and many skills. Start from [`hermes`](../../examples/bots/hermes), which uses its own image. It is large, and in our test it took about 600 MB of memory: leave `size` at `memory: 2g`.

**The model.** The example uses Anthropic. For another provider, change `provider` in `hermes-config.yaml`, and the model and the key in `bot.yaml`.

**What the example changes in Hermes, and why:**

| | |
|---|---|
| A line added to its ACP server, in the `Dockerfile` | Hermes takes tools over HTTP but [does not say so](https://github.com/NousResearch/hermes-agent/issues/124910), and `ahoy bot` does not start a program that does not. When a version corrects it, the build stops there, and that `RUN` can go |
| `--mode dont_ask` | In any other mode it asks before it writes a file, and in a bot that is a no |
| `external_dirs: [/bot/skills]` | It does not look for skills in the folder it works in |
| `memory` off, and `disabled_toolsets` | Its memory and its search of past sessions are one for the whole bot: what somebody tells it could come out with somebody else. Each conversation still remembers what was said in it |
| `allow_lazy_installs: false` | It would download plugins when it starts, which makes it slower |

Two things to know:

- **With its memory off, conversations are still not walled off from each other.** They are in the same `/data`, and with a terminal, or the tools that read files, the agent can look for them. For people who should not know of each other, make one bot for each.
- **`ahoy bot check` says `FAIL finds its skills`**, and the bot does find them. The check puts its skill in a folder of its own, and Hermes only looks in `/bot/skills`. The rest has to pass:

  ```sh
  docker build -t my-bot .
  docker run --rm -e ANTHROPIC_API_KEY -e MODEL=claude-sonnet-5-5 --entrypoint ahoy my-bot bot check --mode dont_ask -- hermes acp
  ```

## Use another program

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

## Messages that arrive while it works

People write in several messages, and change their mind. There are two ways to take what arrives in a conversation that the bot is working on:

| | |
|---|---|
| `steer` | It goes in the turn that runs, and the model reads it in its next step |
| `queue` | It waits. When the turn ends, everything that waited goes together in the next one |

`queue` works with any program, because `ahoy bot` keeps the messages. `steer` needs a program that takes them in the middle of a turn, and the program itself says so. With one that does not, `steer` still does something, because `ahoy bot` also looks just before each answer, whatever the program is. If something arrived that the model may not have read, the answer is not sent: the model gets it back with what it missed, and answers everything at once. This happens once in each turn, so somebody who never stops writing still gets an answer.

### What the program has to do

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

### A program with a way of its own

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
