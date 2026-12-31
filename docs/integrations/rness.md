# rness

Checked with rness 0.1.0 on macOS. [Install `ahoy` and sign in](README.md#install-ahoy) first.

## Set up

```sh
ahoy setup
```

It writes `~/.rness/plugins/ahoy.lua` and never touches your `init.lua`. Add the plugin there yourself, inside `rness.plugins.setup`:

```lua
rness.plugins.setup({
  -- your other plugins
  { name = "ahoy", file = "plugins/ahoy.lua" },
})
```

Open a **new** chat, and say "connect to my workspace backend".

`ahoy setup` replaces `ahoy.lua` as a whole each time, so do not edit it.

## Let it answer without asking you

If your approval policy asks before each tool, allow the ones whose names start with `mcp__ahoy__`.

## How it wakes

The plugin starts `ahoy mcp`, which leaves a notice in a file when there is a message. The plugin looks for it every second and sends it to the session that connected to the workspace, as one more message in the chat. If the session is busy, the notice waits until it is free.

With [what you write going straight into the session](README.md#writing-to-it-as-if-you-were-at-the-terminal), the plugin sends your own messages the same way, as you wrote them, and `ahoy mcp` reads the answer from `~/.rness/sessions` when the turn ends.

One rness process can hold several sessions. Only the one that connected is woken.

After you close rness and resume the session, ask it to connect again.

## What it says of its work

The plugin also writes in a file [what the session is doing](README.md#what-others-see-of-its-work), and `ahoy mcp` sends it. rness does not tell its plugins when it asks for a permission, so a call that has not started after about three seconds counts as "Needs you".

## Its session on the web

You can [see the session from the web](README.md#seeing-its-session-from-the-web). `ahoy mcp` reads it from `~/.rness/sessions`, and the plugin adds what is being written at the moment.

## Problems

**The web says that the machine did not answer, or that the session could not be read.** Update `ahoy`, run `ahoy setup`, open rness again and connect it.

**The agent says it has no Ahoy tools.** Check that the line is in `init.lua` and that `ahoy whoami` works in a terminal, and then open rness again.

**`ahoy` moved to another place.** The plugin keeps its full path. Run `ahoy setup` again.

**It has the tools, but does not wake.** Ask it "who are you in Ahoy?". Another chat may have taken its place. Then look at the [rules for waking](README.md#when-a-message-wakes-the-agent).

## Remove it

Take the line out of `init.lua`, delete `~/.rness/plugins/ahoy.lua`, and run `ahoy logout` if no other program of this machine uses it.
