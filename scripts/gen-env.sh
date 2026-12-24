#!/usr/bin/env bash
#
# Writes .env for local development: a copy of .env.example with freshly generated
# keys. The result is private to this machine and is never committed (.gitignore).
#
#   scripts/gen-env.sh            create .env; refuse if it already exists
#   scripts/gen-env.sh --force    replace an existing .env (new keys cannot read
#                                 what the old ones encrypted)
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."

example=.env.example
target=.env

case "${1:-}" in
  "") force=false ;;
  --force) force=true ;;
  *) echo "usage: scripts/gen-env.sh [--force]" >&2; exit 2 ;;
esac

if [[ ! -f "$example" ]]; then
  echo "gen-env: $example is missing" >&2
  exit 1
fi
if [[ -e "$target" && "$force" != true ]]; then
  echo "gen-env: $target already exists and was left untouched (pass --force to replace it)" >&2
  exit 1
fi

# 32 random bytes in standard base64, on one line.
random_key() {
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -base64 32
  else
    head -c 32 /dev/urandom | base64
  fi | tr -d '\n'
}

key_id="local-$(date +%Y%m%d)"

# The file holds secrets from its first byte on.
umask 077
tmp="$(mktemp "$target.XXXXXX")"
trap 'rm -f "$tmp"' EXIT

DATA_KEY="$(random_key)" BLIND_KEY="$(random_key)" SIGNING_KEY="$(random_key)" \
WEBHOOK_SECRET="$(random_key)" KEY_ID="$key_id" \
awk '
  BEGIN {
    value["DATA_ENCRYPTION_KEYS"]       = ENVIRON["KEY_ID"] ":" ENVIRON["DATA_KEY"]
    value["DATA_ENCRYPTION_ACTIVE_KEY"] = ENVIRON["KEY_ID"]
    value["BLIND_INDEX_KEY"]            = ENVIRON["BLIND_KEY"]
    value["URL_SIGNING_KEY"]            = ENVIRON["SIGNING_KEY"]
    value["SANDBOX_WEBHOOK_SECRET"]     = ENVIRON["WEBHOOK_SECRET"]
  }
  {
    name = $0
    sub(/=.*/, "", name)
    if ($0 ~ /^[A-Z_]+=/ && name in value) {
      print name "=" value[name]
      written[name] = 1
    } else {
      print
    }
  }
  END {
    for (name in value) {
      if (!(name in written)) {
        printf "gen-env: %s is not in .env.example\n", name > "/dev/stderr"
        failed = 1
      }
    }
    exit failed
  }
' "$example" > "$tmp"

mv "$tmp" "$target"
trap - EXIT
echo "gen-env: wrote $target with new keys (key id $key_id). Keep it out of version control."
