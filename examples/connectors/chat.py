"""A connector whose service is this terminal: what you type arrives in the
channel as someone outside, and what the team sends them is printed here.

    AHOY_URL=https://ahoy.example.com AHOY_TOKEN=ahc_... python3 chat.py 519 Ana

Put your service where this reads the terminal and where it prints.
"""

import json
import os
import sys
import threading
import time
import urllib.error
import urllib.request
import uuid

URL = os.environ["AHOY_URL"].rstrip("/") + "/connect/v1"
KEY = os.environ["AHOY_TOKEN"]


def call(method, path, body=None):
    """Asks Ahoy, and again while the answer is that it cannot now."""
    data = None if body is None else json.dumps(body).encode()
    while True:
        request = urllib.request.Request(URL + path, data, {"Authorization": "Bearer " + KEY}, method=method)
        try:
            with urllib.request.urlopen(request, timeout=60) as answer:
                return json.loads(answer.read() or "null")
        except urllib.error.HTTPError as e:
            if e.code != 429 and e.code < 500:
                print(f"{method} {path}: {e.code} {e.read().decode()}", file=sys.stderr, flush=True)
                os._exit(1)  # of both threads: trying again would not help
            time.sleep(int(e.headers.get("Retry-After") or 5))
        except OSError:
            time.sleep(5)


def deliver():
    sent = set()  # a real one keeps it on the disk
    while True:
        for item in call("GET", "/outbox")["items"]:
            # The same one comes again if Ahoy did not hear that it was sent.
            if item["id"] not in sent:
                print(f"{item['by']['name']}: {item['text']}", flush=True)
                for f in item["files"]:
                    print(f"  [{f['name']}, {f['size']} bytes, at GET /files/{f['id']}]", flush=True)
                sent.add(item["id"])
            call("POST", "/outbox/" + item["id"], {"state": "sent"})


def main():
    number, name = sys.argv[1:3]
    print(f"Connected as {call('GET', '')['name']}", flush=True)
    threading.Thread(target=deliver, daemon=True).start()
    for line in sys.stdin:
        if line.strip():
            # The id is made once, before trying: repeated with it, nothing is posted twice.
            call("POST", "/messages", {
                "id": str(uuid.uuid4()),
                "thread": number,
                "from": {"id": number, "name": name},
                "text": line.strip(),
            })


main()
