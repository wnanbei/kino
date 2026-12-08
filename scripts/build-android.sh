#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

if [ -z "${JAVA_HOME:-}" ] && [ -d "/opt/homebrew/opt/openjdk@21/libexec/openjdk.jdk/Contents/Home" ]; then
  export JAVA_HOME="/opt/homebrew/opt/openjdk@21/libexec/openjdk.jdk/Contents/Home"
fi
if [ -z "${ANDROID_HOME:-}" ] && [ -d "$HOME/Library/Android/sdk" ]; then
  export ANDROID_HOME="$HOME/Library/Android/sdk"
fi

_orig_ks="${KINO_KEYSTORE:-}"
_orig_alias="${KINO_KEY_ALIAS:-}"
_orig_pass="${MYGO_ANDROID_KEYSTORE_PASSWORD:-}"
_orig_keypass="${MYGO_ANDROID_KEY_PASSWORD:-}"

SIGNING_ENV="${KINO_SIGNING_ENV:-$HOME/.config/kino/signing.env}"
if [ -f "$SIGNING_ENV" ]; then
  set -a
  # shellcheck disable=SC1090
  . "$SIGNING_ENV"
  set +a
fi

[ -n "$_orig_ks" ] && KINO_KEYSTORE="$_orig_ks"
[ -n "$_orig_alias" ] && KINO_KEY_ALIAS="$_orig_alias"
[ -n "$_orig_pass" ] && MYGO_ANDROID_KEYSTORE_PASSWORD="$_orig_pass"
[ -n "$_orig_keypass" ] && MYGO_ANDROID_KEY_PASSWORD="$_orig_keypass"

MYGO_BACKUP=""
cleanup() {
  if [ -n "$MYGO_BACKUP" ] && [ -f "$MYGO_BACKUP" ]; then
    mv "$MYGO_BACKUP" "$ROOT_DIR/mygo.json"
  fi
}
trap cleanup EXIT INT TERM

if [ -n "${KINO_KEYSTORE:-}" ] && [ -f "${KINO_KEYSTORE}" ] && [ -n "${MYGO_ANDROID_KEYSTORE_PASSWORD:-}" ]; then
  export MYGO_ANDROID_KEYSTORE_PASSWORD
  if [ -n "${MYGO_ANDROID_KEY_PASSWORD:-}" ]; then
    export MYGO_ANDROID_KEY_PASSWORD
  fi
  KEY_ALIAS="${KINO_KEY_ALIAS:-kino}"
  MYGO_BACKUP="$(mktemp)"
  cp "$ROOT_DIR/mygo.json" "$MYGO_BACKUP"
  if command -v jq >/dev/null 2>&1; then
    jq --arg ks "$KINO_KEYSTORE" --arg alias "$KEY_ALIAS" \
      '.android.keystore = $ks | .android.keyAlias = $alias' \
      "$MYGO_BACKUP" > "$ROOT_DIR/mygo.json"
  else
    python3 - "$MYGO_BACKUP" "$ROOT_DIR/mygo.json" "$KINO_KEYSTORE" "$KEY_ALIAS" <<'PY'
import json, sys
src, dst, ks, alias = sys.argv[1:5]
with open(src, "r", encoding="utf-8") as f:
    data = json.load(f)
data.setdefault("android", {})
data["android"]["keystore"] = ks
data["android"]["keyAlias"] = alias
with open(dst, "w", encoding="utf-8") as f:
    json.dump(data, f, indent=2)
    f.write("\n")
PY
  fi
  echo "Using persistent release keystore: $KINO_KEYSTORE (alias: $KEY_ALIAS)"
else
  echo "Warning: persistent signing config not found; falling back to debug keystore." >&2
fi

MYGO_VERSION="$(go list -m -f '{{.Version}}' github.com/egoist/mygo)"
go run "github.com/egoist/mygo/cmd/mygo@${MYGO_VERSION}" build -platform android/arm64 "$@"
