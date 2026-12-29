#!/bin/sh
# Waits for messages of the workspace this chat has just connected to and leaves
# a notice in it, which starts a turn. It gets a pass that only serves to wait;
# it never sees what the messages say. It ends when the chat disconnects, when
# another listener takes its place or when Codex ends.
set -u
server=@SERVER@

in=$(cat)
field() { printf '%s' "$in" | tr '\n' ' ' | sed -n "s/.*\"$1\": *\"\([A-Za-z0-9_-]*\)\".*/\1/p"; }
thread=$(field session_id)
pass=$(field ahoy_wake)
if [ -z "$thread" ] || [ -z "$pass" ]; then exit 0; fi

codex=$(command -v codex) || codex=${CODEX_HOME:-$HOME/.codex}/packages/app-server-daemon/current/bin/codex
[ -x "$codex" ] || exit 0
mine=${PLUGIN_DATA:?}/$thread
mkdir -p "$PLUGIN_DATA" && echo $$ >"$mine" || exit 0
current() { [ "$(cat "$mine" 2>/dev/null)" = $$ ] && kill -0 "$PPID" 2>/dev/null; }

# The pass goes through the input of curl, where other users of this machine
# cannot read it.
call() {
  printf 'header = "Authorization: Bearer %s"\n' "$pass" |
    curl -sS --max-time 60 -K - -w '\n%{http_code}' "$@" "$server/mcp/wake" 2>/dev/null
}

while current; do
  got=$(call)
  case ${got##*
} in
    200) ;;
    401 | 403 | 410) break ;;
    *) sleep 15; continue ;;
  esac
  total=$(printf '%s' "$got" | sed -n 's/.*"total": *\([0-9]*\).*/\1/p')
  items=$(printf '%s' "$got" | sed -n 's/.*"items": *\(\[[^]]*\]\).*/\1/p')
  if [ "${total:-0}" -gt 0 ] && current; then
    what='a new message'
    [ "$total" -gt 1 ] && what="$total new messages"
    if "$codex" queue --thread "$thread" --message "You have $what in Ahoy. Read your inbox with the ahoy inbox tool, answer what needs an answer with send_message, or with prepare_reply what your owner asks you to prepare, and acknowledge what you dealt with." >/dev/null 2>&1; then
      # Asking again before this is noted would wake it for the same.
      while current; do
        got=$(call -H 'Content-Type: application/json' --data "{\"items\":$items}")
        case ${got##*
} in 204 | 400 | 401 | 403 | 410) break ;; esac
        sleep 15
      done
    else
      sleep 15
    fi
  fi
  sleep 2
done
[ "$(cat "$mine" 2>/dev/null)" = $$ ] && rm -f "$mine"
exit 0
