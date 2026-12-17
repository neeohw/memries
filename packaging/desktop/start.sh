#!/bin/sh
# Starts Memries: the server, and Caddy in front of it for the web interface.
# Ctrl+C stops both.
set -eu
cd "$(dirname "$0")"

if ! command -v caddy >/dev/null 2>&1; then
  echo "Caddy is missing. Install what Memries needs with:" >&2
  echo "  brew install vips ffmpeg exiftool caddy" >&2
  exit 1
fi

if [ ! -f memries.yaml ]; then
  # It holds the session key, so it is created readable by its owner only.
  (
    umask 077
    KEY="$(head -c 32 /dev/urandom | base64 | tr -d '\n')" PICTURES="$HOME/Pictures" awk '
      function put(mark, value,   at) {
        at = index($0, mark)
        if (at) $0 = substr($0, 1, at - 1) value substr($0, at + length(mark))
      }
      {
        put("replace-with-32-byte-random-base64", ENVIRON["KEY"])
        put("replace-with-your-pictures-folder", ENVIRON["PICTURES"])
        print
      }
    ' memries.example.yaml > memries.yaml.new
    mv memries.yaml.new memries.yaml
  )
  echo "Created memries.yaml. Photos can be added from $HOME/Pictures."
fi

caddy run --config Caddyfile --adapter caddyfile &
CADDY=$!
trap 'kill "$CADDY" 2>/dev/null || true' EXIT
trap 'exit 130' INT TERM

echo "Memries: http://localhost:5988"
bin/memries-server --config memries.yaml
