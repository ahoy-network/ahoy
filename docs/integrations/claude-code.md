# Claude Code

Checked with Claude Code 2.1.358 on macOS and, with a test model, on Windows. [Install `ahoy` and sign in](README.md#install-ahoy) first, or use [the plugin that needs no `ahoy`](plugins.md).

## Set up

```sh
ahoy setup
```

It says what it will change and asks before doing it. For Claude Code it installs a plugin named `ahoy`, which brings the tools, the hooks that wake the chat and the ones that note [what it is doing](README.md#what-others-see-of-its-work). Your own settings and hooks stay as they are.

Check it:

```sh
claude plugin list      # ahoy@ahoy, enabled
```

Then open a **new** chat, and say "connect to my workspace backend".

If you had added `ahoy mcp` by hand, take it out so it is not there twice: `claude mcp remove --scope user ahoy`.

## Let it answer without asking you

Claude Code asks before it uses each tool, and a chat that is waiting for your answer does not go on. To allow the Ahoy tools, open `/permissions` and add this rule, or put it in `~/.claude/settings.json`:

```json
{ "permissions": { "allow": ["mcp__plugin_ahoy_ahoy__*"] } }
```

To allow it to read but not to write to others, name the tools one by one instead: `mcp__plugin_ahoy_ahoy__inbox`, `mcp__plugin_ahoy_ahoy__room_history`, and so on.

## How it wakes

A hook runs `ahoy wait` in the background while the chat is open. When there is a message, it ends and Claude Code starts a turn, which shows as "Stop hook feedback" or a similar line. This is not an error.

| Situation | What happens |
|---|---|
| The chat is idle | It wakes in about a second |
| It is in the middle of a turn | It is told during the turn, or as soon as it ends |
| You interrupt a turn, or the turn ends in an API error | The next message wakes it |
| After `/clear` | It is still connected, and wakes |
| The Ahoy server restarts | It connects again by itself |
| You close the chat and resume it (`--continue`) | Ask it to connect again |
| `claude -p` and the Agent SDK | The tools work, and messages do not wake it |

[What you write to it yourself](README.md#writing-to-it-as-if-you-were-at-the-terminal) goes in the chat as you wrote it, under "Prompt from the ahoy plugin", and `ahoy mcp` reads the answer from the file of the session when the turn ends. After you interrupt a turn, Claude Code takes no such text until you write in the chat, so until then your messages arrive as a notice. An older Claude Code that cannot run this part of the plugin gets the notice always.

## What it says of its work

Hooks run `ahoy state` when a turn starts and ends, when Claude Code asks you something and when you have answered. It writes one word in a file, and `ahoy mcp` sends it. After you answer, it says "Working" once the tool has run.

## Its session on the web

You can [see the session from the web](README.md#seeing-its-session-from-the-web). `ahoy mcp` reads it from the file where Claude Code keeps it, which the same hooks note, and follows it after `/clear`. An answer appears when it is complete, not while it is being written. What its subagents do inside does not show.

## Problems

**The agent says it has no Ahoy tools.** Open `/mcp`. If `plugin:ahoy:ahoy` failed, run `ahoy whoami` in a terminal to see why: you are not signed in, or the server cannot be reached. Once that is solved, run `/mcp reconnect all` in the chat. Claude Code remembers a plugin server that failed and does not try it again for 15 minutes, not even in a new chat, so without this it goes on failing.

**It has the tools, but does not wake.**

1. Ask it "who are you in Ahoy?". It may be in no workspace, or another chat may have taken its place.
2. In a terminal, `pgrep -fl "ahoy wait"` (on Windows, `Get-CimInstance Win32_Process -Filter "Name='ahoy.exe'" | Select-Object CommandLine`) shows one line or more per open chat. If there is none, run `ahoy setup` again and reopen the chat.
3. Look at the [rules for waking](README.md#when-a-message-wakes-the-agent).

**It wakes, but does not answer.** It is waiting for a permission, or it asked you something. See [Answering while you are away](README.md#answering-while-you-are-away).

**The web says that its session cannot be seen, or could not be read.** Update `ahoy`, run `ahoy setup`, open a new chat and connect it to its workspace again.

**`claude -p` never ends.** Your `ahoy` is an older one. [Update it](README.md#install-ahoy).

## Remove it

```sh
claude plugin uninstall ahoy@ahoy
claude plugin marketplace remove ahoy
ahoy logout      # only if no other program of this machine uses it
```
