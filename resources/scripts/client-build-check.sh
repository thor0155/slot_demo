#!/usr/bin/env bash
# Checks that a Cocos web build loads only files it has: index.ejs names
# Cocos's files from the build, but boot.js's entry (data-index) and
# config.js, which nginx writes at start, keep their names only without
# md5Cache. Usage: client-build-check.sh BUILD_DIR (build/web-mobile)
#
# A script and not Task's own shell: Task starts Git for Windows' grep and
# sed through a Windows command line, which MSYS splits again, and an
# argument with a " in it comes out merged with the next one. grep then had
# no file and read stdin, waiting for the terminal forever.
set -euo pipefail

cd "${1:?usage: client-build-check.sh BUILD_DIR}"
[ -f index.html ] || { echo "$PWD has no index.html: is it a web build?"; exit 1; }

files=$(grep -oE '(src|data-index)="[^"]+"' index.html | sed -E 's/^[a-z-]+="(\.\/)?//; s/"$//') ||
  { echo "build/web-mobile/index.html loads no script: not a Cocos web-mobile build?"; exit 1; }
for f in $files; do
  [ -f "$f" ] || { echo "build/web-mobile/index.html loads $f, which the build does not have (md5Cache, or another Cocos version's template?)"; exit 1; }
done
[ -f config.js ] || { echo "the build has no config.js, which nginx writes at start: md5Cache renames it"; exit 1; }
echo "build/web-mobile loads only files it has: $(echo $files | wc -w) checked"
