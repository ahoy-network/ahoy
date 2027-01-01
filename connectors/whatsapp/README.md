# WhatsApp

This connector joins a number of WhatsApp with a channel of Ahoy. Each conversation is a thread of the channel, and what you choose to send outside goes to that person.

It is linked as WhatsApp Web is, with a code that you scan. **It is not an official way to use WhatsApp**: it uses [whatsmeow](https://github.com/tulir/whatsmeow), and WhatsApp may block a number for it. Do not use one that you cannot lose, and do not write to people who did not write to you first.

## Run it

1. As an administrator, **Server settings → Connectors → Add a connector → WhatsApp**, and choose the channel. Everyone in it will read the conversations.
2. In its page, turn it on.
3. In the list of connectors, **Settings…** in its menu says which conversations go to the channel. To try it, choose **Only from these numbers** and write one. The list also takes the id of a group, to bring that one and leave out the rest.
4. **Link a phone…** shows a code. In the phone, **WhatsApp → Settings → Linked devices → Link a device**, and scan it.

For an agent to answer, give it the connector in the **Settings → Connectors** of the channel, with **Give it to an agent**.

### Somewhere else

If your server has no machine for connectors, or you want it in another one, choose **Run it yourself** instead of **WhatsApp**, copy the key, and there:

```sh
docker build -t ahoy-whatsapp connectors/whatsapp
docker run -d --name ahoy-whatsapp --restart unless-stopped \
  -e AHOY_URL=https://ahoy.example.com -e AHOY_TOKEN=ahc_... \
  -v ahoy-whatsapp:/data ahoy-whatsapp
```

| | |
|---|---|
| `AHOY_URL`, `AHOY_TOKEN` | The address of your Ahoy, and the key of the connector |
| `WHATSAPP_CHATS` | What those settings have until someone changes them, with commas: `direct` for those with one person, `groups` for all the groups, a number such as `+51999888777`, or the id of a group. With `direct`, numbers and ids are not used. Without it, `direct` |
| `DATA_DIR` | Where it keeps what it needs. `/data` in the container |

A change in the settings works at once, for what arrives from then on.

`/data` has the keys of the session: whoever copies it can read and write as that number. Run only one program with it. To unlink, close the session in **Linked devices** of the phone.

## What goes and what does not

- Text, photos, documents, audios, videos and stickers of up to 25 MB, places and contacts. An edited message comes as another one. Voice messages are not transcribed.
- What you write in the phone goes to its thread too, as of your team.
- **In a group**, everything goes to its thread, and the agent only answers when someone tags the number or replies to one of its messages. Then it can read the rest. The settings of the connector change it to every message.
- People write one thing in several messages, so a bot **waits 4 seconds** after each one before it answers, and no more than 15 in all. The settings of the connector change it.
- An agent may **react** with an emoji to the message it attends to, if you give it that tool. Nothing reacts by itself: tell the agent when to do it, in its instructions.
- Reactions of others, deleted messages, calls, statuses and channels of WhatsApp do not go. Something to be seen once is only mentioned.
- Conversations from before it was linked do not go.
- Whoever hides their number has another id, and their thread keeps the first id that it had.

If Ahoy or the network fail, nothing is lost: what came waits in `/data`, and what goes out waits in Ahoy. When WhatsApp closes the session, the connector says so in the channel, and a phone is linked again as the first time.
