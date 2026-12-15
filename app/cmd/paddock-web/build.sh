#!/bin/sh
# build.sh: the website's live demo (site/demo): Paddock's native UI on the
# sample workspace, compiled to WebAssembly by `mygo build -platform web`,
# loaded by web/index.html; run it before a site deploy (site/demo is not in
# git). The WebAssembly is named by its content, so
# site/_headers caches it for good; index.html is served fresh.
set -e
cd "$(dirname "$0")/../.."            # app/
OUT=../site/demo
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
# Quiet when it works; the compiler's output when it does not.
if ! go tool mygo build -platform web -o "$TMP" ./cmd/paddock-web >"$TMP.log" 2>&1; then
	cat "$TMP.log" >&2; rm -f "$TMP.log"; echo "build.sh: the web build failed" >&2; exit 1
fi
rm -f "$TMP.log"
WASM=$(cd "$TMP/web" && ls *.wasm)
rm -rf "$OUT" && mkdir -p "$OUT"
cp "$TMP/web/wasm_exec.js" "$OUT/"
# Cloudflare serves files up to 25 MiB: the WebAssembly goes in parts of
# 14 MiB (paddock-web.<hash>.1.wasm, .2.wasm …), joined by index.html.
base=${WASM%.wasm}
(cd "$TMP/web" && split -b 14m "$WASM" part.)
n=0 list=""
for f in "$TMP"/web/part.*; do
	n=$((n + 1))
	mv "$f" "$OUT/$base.$n.wasm"
	list="$list${list:+, }\"$base.$n.wasm\""
done
sed "s#\"app.wasm\"#$list#" cmd/paddock-web/web/index.html > "$OUT/index.html"
grep -q "$base.1.wasm" "$OUT/index.html"
size=$(wc -c < "$TMP/web/$WASM")
gz=$(gzip -9 -c "$TMP/web/$WASM" | wc -c)
echo "demo: $OUT/$base.*.wasm ($n parts): $((size / 1000000)).$((size / 100000 % 10)) MB, gzip $((gz / 1000000)).$((gz / 100000 % 10)) MB"
