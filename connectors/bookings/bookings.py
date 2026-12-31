"""An app of its own, whose tools an agent uses: the bookings of a restaurant.

Upload this folder as a zip, or run it yourself:

    AHOY_URL=https://ahoy.example.com AHOY_TOKEN=ahc_... python3 bookings.py

What it shows is who may touch what. Whoever is outside only reaches their own
bookings, because the app looks them up by who Ahoy says is asking and never by
something the agent wrote.
"""

import json
import os
import signal
import sqlite3
import sys
import time
import urllib.error
import urllib.request

URL = os.environ["AHOY_URL"].rstrip("/") + "/connect/v1"
KEY = os.environ["AHOY_TOKEN"]
TABLES = int(os.environ.get("TABLES", "10"))

HOUR = {"type": "object", "properties": {"hour": {"type": "string", "description": "as 20:00"}}, "required": ["hour"]}
TOOLS = [
    {"name": "book", "description": "Books a table today for the person in this conversation.", "input": HOUR, "for": "customer", "delicate": False},
    {"name": "my_bookings", "description": "The bookings of the person in this conversation.", "for": "customer", "delicate": False},
    {"name": "cancel_my_booking", "description": "Cancels a booking of the person in this conversation.", "input": HOUR, "for": "customer", "delicate": True},
    {"name": "all_bookings", "description": "Every booking of today, with the name of each person.", "for": "team", "delicate": False},
]

db = sqlite3.connect(os.environ.get("BOOKINGS_DB", "bookings.db"))
db.execute("CREATE TABLE IF NOT EXISTS bookings (via TEXT, person TEXT, name TEXT, hour TEXT, PRIMARY KEY (via, person, hour))")


class Refused(Exception):
    """What the agent is told when something cannot be done."""


def do(tool, arguments, caller):
    if tool == "all_bookings":
        return listed(db.execute("SELECT hour || ' ' || name FROM bookings ORDER BY hour"))
    who = caller.get("from")
    if not who:
        raise Refused("this is only for somebody outside")
    # Both: the same id in another service may be somebody else.
    person = (who["via"], who["id"])
    if tool == "my_bookings":
        return listed(db.execute("SELECT hour FROM bookings WHERE via = ? AND person = ? ORDER BY hour", person))
    hour = arguments.get("hour")
    if not isinstance(hour, str) or not hour:
        raise Refused("say the hour, as 20:00")
    if tool == "book":
        taken = db.execute("SELECT COUNT(*) FROM bookings WHERE hour = ? AND (via, person) <> (?, ?)", (hour, *person)).fetchone()[0]
        if taken >= TABLES:
            raise Refused(f"there is no table left at {hour}")
        db.execute("INSERT OR IGNORE INTO bookings VALUES (?, ?, ?, ?)", (*person, who["name"], hour))
        return f"Booked at {hour}."
    if tool == "cancel_my_booking":
        if not db.execute("DELETE FROM bookings WHERE via = ? AND person = ? AND hour = ?", (*person, hour)).rowcount:
            raise Refused(f"they have no booking at {hour}")
        return f"Cancelled the one at {hour}."
    raise Refused(f"there is no tool {tool}")


def listed(rows):
    return "\n".join(row[0] for row in rows) or "None."


def ask(method, path, body=None):
    data = None if body is None else json.dumps(body).encode()
    request = urllib.request.Request(URL + path, data, {"Authorization": "Bearer " + KEY}, method=method)
    with urllib.request.urlopen(request, timeout=60) as answer:
        return json.loads(answer.read() or "null")


def answer(call):
    try:
        with db:
            said = {"state": "done", "result": do(call["tool"], call["arguments"], call["caller"])}
    except Refused as e:
        said = {"state": "failed", "error": str(e)}
    try:
        ask("POST", "/calls/" + call["id"], said)
    except OSError as e:
        # Not tried again: after some seconds nobody waits for it, and the agent
        # is told that nobody knows. The other calls still have to be done.
        print(f"{call['tool']}: {e}", file=sys.stderr, flush=True)


def main():
    # The first process of a container ignores this signal unless it says so, and
    # turning it off would take a minute.
    signal.signal(signal.SIGTERM, lambda *_: sys.exit())
    declared = False
    while True:
        try:
            if not declared:
                ask("PUT", "/tools", {"tools": TOOLS})
                declared = True
                print("Connected", flush=True)
            for call in ask("GET", "/outbox")["calls"]:
                answer(call)
        except urllib.error.HTTPError as e:
            if e.code != 429 and e.code < 500:
                raise SystemExit(f"{e.code} {e.read().decode()}")
            time.sleep(int(e.headers.get("Retry-After") or 5))
        except OSError:
            time.sleep(5)


main()
