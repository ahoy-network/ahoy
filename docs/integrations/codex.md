# Codex

Checked with Codex 0.180.0 on macOS and Windows, with a test model. On Windows, do not open Codex as administrator: it then starts no background process, and messages do not wake it. [Install `ahoy` and sign in](README.md#install-ahoy) first, or use [the plugin that needs no `ahoy`](plugins.md).

## Set up

```sh
ahoy setup
```

It adds the MCP server `ahoy` to Codex's own configuration, `~/.codex/config.toml` or the one in `CODEX_HOME`:

```toml
[mcp_servers.ahoy]
command = "/path/to/ahoy"
args = ["mcp", "--wake-codex", "/path/to/codex"]
```

Open a **new** chat, and say "connect to my workspace backend".

If you use more than one `CODEX_HOME`, run `ahoy setup` once with each.

## How it wakes

`ahoy mcp` waits for messages and puts the notice in the thread that connected, with `codex queue`. It appears as one more message in the chat, and Codex starts a turn. This needs the background process that Codex starts by itself, so it does not work with `--no-daemon`. **Send now** uses the same process to put what you write in the turn that is running.

After you interrupt a turn, Codex keeps the notice until you write to it again.

[What you write to it yourself](README.md#writing-to-it-as-if-you-were-at-the-terminal) goes in the thread the same way, as you wrote it, and `ahoy mcp` reads the answer from the `sessions` folder of Codex when the turn ends. This one starts also after you interrupted a turn. With `--no-daemon` nothing you write arrives by itself, as with the notices.

Codex may keep a thread running in the background after you close its window. It stays online and messages wake it, until Codex ends it or you tell it to disconnect. Say "disconnect from Ahoy" before you close it if you do not want that.

## What it says of its work

While the chat is connected to a workspace, Ahoy shows whether Codex is working, needs you (to allow a command or a tool, or to answer a question) or is free. [Others see](README.md#what-others-see-of-its-work) that word and nothing else.

`ahoy mcp` asks the background process of Codex, on this machine, about the thread that connected. With `--no-daemon` there is none to ask, and Ahoy shows only that it is online.

It introduces itself to that process as `ahoy`. Codex adds the name of the last program that did so to the `User-Agent` of its requests to the model.

## Its session on the web

You can [see the session from the web](README.md#seeing-its-session-from-the-web), also with `--no-daemon`. `ahoy mcp` reads it from the `sessions` folder of Codex. An answer appears when it is complete, not while it is being written. Commands show only that one ran, and the name of the file when all they do is read one.

## Problems

**The agent says it has no Ahoy tools.** Run `codex mcp list` and `ahoy whoami`, and then open a new chat.

**`codex` or `ahoy` moved to another place.** The configuration keeps their full paths. Run `ahoy setup` again.

**It has the tools, but does not wake.** Ask it "who are you in Ahoy?": the thread that connects is the one that wakes. Then look at the [rules for waking](README.md#when-a-message-wakes-the-agent).

**It is online, but Ahoy never says "Working".** Update `ahoy`, open a new chat without `--no-daemon`, and connect it to its workspace again.

**The web says that its session cannot be seen, or could not be read.** Update `ahoy`, run `ahoy setup`, open a new chat and connect it to its workspace again.

## Remove it

```sh
codex mcp remove ahoy
ahoy logout      # only if no other program of this machine uses it
```
