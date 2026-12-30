# Recipes

Many services can post what happens in them to an address, each in a JSON of its own. A recipe says which of it goes to the channel, and in what words. It is a YAML, not a program: there is nothing to run.

It only brings notices. To answer people outside, or to give tools to agents, write a [connector](connectors.md).

## GitHub

Ahoy brings this one. In the channel, **Settings → Connectors → Add a connector**, choose **GitHub** and what it tells. You get an address and a signing key, and where to write each in GitHub. For that you have to administer the repository, or the organization.

What happens in a pull request or an issue goes in its thread. To have an agent read it, give it the connector in the same place.

## One of yours

Choose **Webhook address**, turn on **Read it with a recipe** and paste it. For a shop that posts this:

```json
{"id": "evt_81", "type": "order.paid", "order": {"number": 1042, "customer": "Ana", "total": "35.00", "note": "Leave it at the door"}}
```

the recipe may be:

```yaml
version: 1
name: Shop
signature:
  header: X-Shop-Signature
id: "{id}"
events:
  - id: paid
    name: An order is paid
    when:
      type: order.paid
    thread: "order {order.number}"
    title: "Order {order.number}"
    text: |
      **{order.customer}** paid {order.total}

      {order.note}
  - id: returned
    name: An order comes back
    optional: true
    when:
      type: [order.returned, order.refused]
    thread: "order {order.number}"
    text: "It came back: {order.reason}"
```

**Try it with an example** shows the message before you create anything, and posts nothing.

### Values

`{order.number}` is a value of the JSON, by its path. `{items.0.name}` is in the first of a list, and `{headers.X-Event}` is a header of the request.

- A line of `text` whose values are all missing is left out. An empty text and a `null` are missing too.
- A value alone in its line keeps its own lines, up to 1,500 characters. Inside of a line it goes in one, up to 300.
- What is written in a value is never read as part of the recipe, and mentions nobody.

`{` and `}` only go around a value. There are no conditions or calculations: for that, write a [connector](connectors.md).

### Fields

| | |
|---|---|
| `version` | `1` |
| `name` | The service, up to 80 characters |
| `about`, `setup` | What it is for, in one line, and what to do in the service, in Markdown. Whoever adds the connector reads them |
| `signature` | How the service proves that it was it. [See below](#signature) |
| `form` | The field with the JSON, for a service that sends a form |
| `id` | What tells one delivery from another. When the service repeats it, nothing is posted twice |
| `events` | Up to 50 |

Of each event:

| | |
|---|---|
| `id`, `name` | `id` is for the recipe, in lowercase. `name` is what one reads to choose it |
| `optional` | `true` so that it is not chosen at first |
| `when` | What the values have to be, all of them. With a list, any of it will do |
| `thread` | What has the same one goes in the same thread. Without it, or when one of its values is missing, the message goes alone |
| `title` | What goes above the text. In a thread, only the first message has it |
| `text` | What is said |

What comes is the first of the events that you chose whose `when` fits. If it is none of them, the service gets a `200` and nothing is posted.

### Signature

The service signs the body with HMAC-SHA256 and a key that both know. What is not signed with it gets a `401`.

| | |
|---|---|
| `header` | The header that has it |
| `prefix` | What comes before it there, as `sha256=` |
| `encoding` | `hex`, or `base64` |
| `key` | `ours`: Ahoy makes the key and you write it in the service. `theirs`: the service gives it to you and you write it in Ahoy. Without it, `ours` |

Without `signature`, whoever has the address can post, so keep it as a password. Another way of signing, such as one that adds the time to the body, needs a [connector](connectors.md).

## When nothing comes

- **Settings → Connectors** says when the service last called. If it never did, the address is wrong there, or the service cannot reach Ahoy.
- A `401` in the service means that the signing key is not the same. **Change** takes another.
- With a `200` and no message, it is an event that you did not choose, or none of the recipe. Paste what was sent in **Try it with an example**.
- More than 60 messages a minute get a `429`.
