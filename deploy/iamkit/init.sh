#!/bin/sh
# Leaves a management key that does not expire in /keys/owner.json, so every
# later `ahoy-server bootstrap` can bring iamkit up to date. `iamkit bootstrap`
# only issues 24h keys: that one is used once, to create the lasting key.
set -eu

: "${OPERATOR_EMAIL:?}" "${IAMKIT_URL:?}"
file=/keys/owner.json
api="$IAMKIT_URL/management/v1"

field() { sed -n "s/.*\"$1\":\"\([^\"]*\)\".*/\1/p"; }

# Only root and the owner of the secrets directory may read the key.
protect() {
  chown "$(stat -c %u:%g /keys)" "$1"
  chmod 0600 "$1"
}

if [ ! -s "$file" ]; then
  rm -f "$file"
  iamkit bootstrap --email "$OPERATOR_EMAIL" --workspace Ahoy --output "$file"
fi
protect "$file"
if grep -q '"expires":"never"' "$file"; then
  echo "management key already issued; nothing to do"
  exit 0
fi

key=$(field management_key <"$file")
if ! created=$(wget -qO- --header "X-API-Key: $key" --header "Content-Type: application/json" \
  --post-data '{"expires_in":"never"}' "$api/keys"); then
  # Not fatal: ahoy-bootstrap decides whether it needs the key this time.
  echo "WARNING: iamkit rejected the management key in deploy/secrets/owner.json (24h keys expire)." >&2
  echo "See 'Replacing the management key' in docs/self-hosting.md." >&2
  exit 0
fi
secret=$(printf %s "$created" | field secret)
[ -n "$secret" ] || { echo "iamkit answered without a key" >&2; exit 1; }

umask 077
printf '{"management_key":"%s","expires":"never"}\n' "$secret" >"$file.tmp"
protect "$file.tmp"
mv "$file.tmp" "$file"
echo "management key issued"
