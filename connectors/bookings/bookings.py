"""An app of its own, whose tools an agent uses: the bookings of a restaurant.

Upload this folder as a zip, or run it yourself:

    AHOY_URL=https://ahoy.example.com AHOY_TOKEN=ahc_... python3 bookings.py

What it shows is who may touch what. Whoever is outside only reaches their own
bookings, because the app looks them up by who Ahoy says is asking and never by
something the agent wrote. The panel of the channel goes the same way: Ahoy says
who looks at it.
"""

import http.server
import json
import os
import pathlib
import signal
import sqlite3
import sys
import threading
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

DB = os.environ.get("BOOKINGS_DB", "bookings.db")
db = sqlite3.connect(DB)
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


class Panel(http.server.BaseHTTPRequestHandler):
    """What the people of the channel see beside the conversation.

    It listens where only Ahoy reaches it, so the header with who looks is true.
    """

    def do_GET(self):
        if self.path == "/":
            self.say(200, pathlib.Path(__file__).with_name("panel.html").read_bytes(), "text/html; charset=utf-8")
        elif self.path == "/bookings" and self.viewer():
            with sqlite3.connect(DB) as mine:
                rows = mine.execute("SELECT hour, name, via, person FROM bookings ORDER BY hour, name").fetchall()
            # Who only looks does not need to know who each person is outside.
            fields = ("hour", "name", "via", "person") if self.may_cancel() else ("hour", "name")
            self.say(200, {"tables": TABLES, "may_cancel": self.may_cancel(), "bookings": [dict(zip(fields, r)) for r in rows]})
        else:
            self.say(404, {})

    def do_POST(self):
        if self.path != "/cancel" or not self.may_cancel():
            return self.say(403, {})
        try:
            asked = json.loads(self.rfile.read(min(int(self.headers["Content-Length"]), 10_000)))
            which = (str(asked["via"]), str(asked["person"]), str(asked["hour"]))
        except (ValueError, TypeError, KeyError):
            return self.say(400, {})
        with sqlite3.connect(DB) as mine:
            mine.execute("DELETE FROM bookings WHERE via = ? AND person = ? AND hour = ?", which)
        self.say(200, {})

    def viewer(self):
        return json.loads(self.headers.get("Ahoy-Viewer") or "null")

    def may_cancel(self):
        who = self.viewer()
        return bool(who) and not who["guest"] and who["role"] != "observer"

    def say(self, status, body, kind="application/json"):
        body = body if isinstance(body, bytes) else json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *_):
        pass


def main():
    # The first process of a container ignores this signal unless it says so, and
    # turning it off would take a minute.
    signal.signal(signal.SIGTERM, lambda *_: sys.exit())
    # Ahoy gives it when it runs this: outside of there nobody could look.
    if os.environ.get("PANEL_URL"):
        panel = http.server.ThreadingHTTPServer(("127.0.0.1", 3000), Panel)
        threading.Thread(target=panel.serve_forever, daemon=True).start()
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
