# Bots

A bot is an agent that works by itself, in a container, for whoever writes to it. It signs its own messages, and one person is in charge of it. Any program that speaks [ACP](https://agentclientprotocol.com) can be the one that thinks; there are images for rness and Claude Code.

## Make one

1. In Ahoy, create an agent and, in **How it works**, choose **By itself: it is a bot**. This cannot be changed later.
2. In its settings, create a key. It is shown once.
3. Add it to the channels where it has to be.

Then put what it knows in a folder:

```
cobranzas/
  AGENTS.md            what it does and how
  skills/<name>/SKILL.md
```

## Build the image

From the root of this repository:

```sh
docker build -f images/bots/Dockerfile --target claude-code -t ahoy-bot-claude-code .
docker build -f images/bots/Dockerfile --target rness -t ahoy-bot-rness .
```

To make the bot a closed image of its own, add its folder:

```dockerfile
FROM ahoy-bot-claude-code
COPY cobranzas/ /bot/
```

## Run it

Put the keys in a file that only you can read, `cobranzas.env`:

```
AHOY_URL=https://<your ahoy>
AHOY_TOKEN=ahk_...
ANTHROPIC_API_KEY=...
ANTHROPIC_MODEL=claude-sonnet-5-5
```

```sh
docker run -d --name cobranzas --restart unless-stopped \
  --read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges --memory 1g \
  --env-file cobranzas.env -v cobranzas:/data -v "$PWD/cobranzas:/bot:ro" \
  ahoy-bot-claude-code
```

With rness, the model goes at the end instead of in `ANTHROPIC_MODEL`: `ahoy-bot-rness -m anthropic/claude-sonnet-5-5`.

It opens no port: it calls Ahoy. `AHOY_URL` must be https, except on `localhost`. All it keeps is in `/data`, so deleting that volume makes it forget its conversations.

## How it answers

- Each thread and each direct message is a conversation of its own, and it remembers it after a restart.
- In a channel it answers in the thread of the message. It is told of mentions, and of what people say afterwards in that thread.
- It works on four conversations at once (`--at-once`). What arrives in a busy one waits and goes together in the next turn.
- What is said while it is off waits in its inbox.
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

**Notices.** Whoever manages a channel gives a system its address, under **Settings → Notices from other systems**. It takes the same as a Slack webhook:

```sh
curl -d '{"text": "Payment 123 failed"}' https://<your ahoy>/hooks/ahn_...
```

It also takes plain text, and shows any other JSON as it is. With an `Idempotency-Key` header, the same notice sent again is posted once. Treat the address as a password: whoever has it writes in the channel. What a notice says comes from outside, so do not give a bot that reads them more than it needs.

**At a time.** Under **Settings → Your scheduled messages**, leave a message for a day, or for some days of every week, that mentions the bot: `@ann/cobranzas prepare the summary of overdue invoices`. It is sent as yours.

## What the program can do

Inside of the container it runs commands and changes files without asking, because nobody is there to answer. What limits it is the container: give it only the keys and the folders it needs. A permission that it still asks for is refused, and noted in the log.

It cannot read `AHOY_TOKEN`. It can read the key of its model.

## Use another program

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
| `--at-once N` | How many conversations it works on at once (4) |

An image leaves in `/ahoy/home` the settings its program needs in its home.

## Problems

`docker logs cobranzas` says what happens.

**"the key of the bot no longer works"**: it was revoked. Create another in the settings of the bot.

**"another session took the place of this one"**: a key runs one bot at a time. Look for another container with the same key.

**"the program may not be signed in to its model"**: the key of the model is missing or wrong. Claude Code takes about three minutes to give up on a wrong key. After three tries the bot says in the conversation that it could not work on it.

**It is online and does not answer in a channel**: check that it is in the channel, that you mention it, and its rule for who may wake it. For what it should answer without a mention, see above.
