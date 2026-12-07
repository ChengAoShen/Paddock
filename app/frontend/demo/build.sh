#!/bin/sh
# build.sh: the website's live demo (site/demo): the pages built as for
# the app, with runtime.js standing in for the MyGo bridge.
# Snapshots (data-en.json, data-zh.json) are recorded from the sample
# workspace with record.js (see its header).
set -e
cd "$(dirname "$0")/.."
OUT=../../site/demo
PAGES_OUT=$OUT npx vite build --logLevel warn
cp demo/runtime.js demo/data-en.json demo/data-zh.json $OUT/ && rm -rf $OUT/files-en $OUT/files-zh $OUT/_files-en $OUT/_files-zh && cp -R demo/_files-en demo/_files-zh $OUT/
rm -rf $OUT/pdfjs/standard_fonts/*.pfb
# the stand-in has to be there before the pages' module runs
sed -i '' 's#<script type="module"#<script src="runtime.js"></script><script type="module"#' $OUT/index.html
grep -q runtime.js $OUT/index.html
echo "demo: $(du -sh $OUT | cut -f1)"
