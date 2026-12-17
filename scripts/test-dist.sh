#!/usr/bin/env bash
# ok/bad selalu keluar 0, jadi pola `uji && ok || bad` aman di sini.
# shellcheck disable=SC2015
# Uji image server distribusi (dist/) tanpa registry: isi dist/site dengan
# berkas tiruan, bangun image, jalankan dengan rootfs hanya-baca + /tmp
# terpisah (seperti di klaster), lalu periksa status, content-type, dan cache.
# Butuh docker.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
ctx="$(mktemp -d)"
tag="easyrun-cli-dist:uji-$$"
name="easyrun-cli-dist-uji-$$"
cleanup() {
  docker rm -f "$name" >/dev/null 2>&1 || true
  docker rmi -f "$tag" >/dev/null 2>&1 || true
  rm -rf "$ctx"
}
trap cleanup EXIT

pass=0
fail=0
ok()  { pass=$((pass + 1)); printf '  ok     %s\n' "$*"; }
bad() { fail=$((fail + 1)); printf '  GAGAL  %s\n' "$*"; }

# Salin build context supaya dist/site milik rilis tidak tersentuh.
cp "$root/dist/Dockerfile" "$root/dist/nginx.conf" "$ctx/"
site="$ctx/site"
mkdir -p "$site/latest" "$site/v9.9.9"
cp "$root/install.sh" "$site/install.sh"
for d in latest v9.9.9; do
  echo program > "$site/$d/easyrun-linux-x86_64"
  echo "0  easyrun-linux-x86_64" > "$site/$d/easyrun-linux-x86_64.sha256"
  echo program > "$site/$d/easyrun-windows-x86_64.exe"
done
echo v9.9.9 > "$site/latest/VERSION"

docker build -q -t "$tag" "$ctx" >/dev/null
docker run -d --name "$name" --read-only --tmpfs /tmp -p 127.0.0.1::8080 "$tag" >/dev/null
port="$(docker port "$name" 8080/tcp | head -n1 | sed 's/.*://')"
for _ in $(seq 1 50); do curl -fs "http://127.0.0.1:$port/cli/install.sh" >/dev/null 2>&1 && break; sleep 0.1; done

# periksa <path> <status> [content-type] [cache-control]
periksa() {
  local h code ct cc
  h="$(curl -s -o /dev/null -D - "http://127.0.0.1:$port$1" | tr -d '\r')"
  code="$(head -n1 <<<"$h" | awk '{print $2}')"
  ct="$(awk -F': ' 'tolower($1)=="content-type"{print $2}' <<<"$h")"
  cc="$(awk -F': ' 'tolower($1)=="cache-control"{print $2}' <<<"$h")"
  [ "$code" = "$2" ] && ok "$1 → $code" || bad "$1 → $code (mau $2)"
  if [ -n "${3:-}" ]; then [ "$ct" = "$3" ] && ok "  content-type $ct" || bad "  content-type '$ct' (mau $3)"; fi
  if [ -n "${4:-}" ]; then [ "$cc" = "$4" ] && ok "  cache $cc" || bad "  cache '$cc' (mau $4)"; fi
}

short="public, max-age=300"
long="public, max-age=31536000, immutable"
txt="text/plain; charset=utf-8"
bin="application/octet-stream"

echo "== berkas"
periksa /cli/install.sh 200 "$txt" "$short"
periksa /cli/latest/easyrun-linux-x86_64 200 "$bin" "$short"
periksa /cli/latest/easyrun-linux-x86_64.sha256 200 "$txt" "$short"
periksa /cli/latest/VERSION 200 "$txt" "$short"
periksa /cli/v9.9.9/easyrun-linux-x86_64 200 "$bin" "$long"
periksa /cli/v9.9.9/easyrun-linux-x86_64.sha256 200 "$txt" "$long"
periksa /cli/v9.9.9/easyrun-windows-x86_64.exe 200 "$bin" "$long"

echo "== tanpa daftar isi folder"
periksa /cli/ 404
periksa /cli/latest/ 403
periksa /cli/v9.9.9/ 403
periksa /cli/tidak-ada 404
periksa / 404

echo "== isi install.sh utuh"
if curl -fs "http://127.0.0.1:$port/cli/install.sh" | cmp -s - "$root/install.sh"; then ok "sama dengan install.sh repo"; else bad "isi berbeda"; fi

echo
echo "lulus: $pass, gagal: $fail"
[ "$fail" -eq 0 ]
