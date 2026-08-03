#!/bin/sh
# Minimal stand-in for a real minifier: strips blank lines and leading spaces.
set -e
file="$1"
tmp="$file.min"
sed -e 's/^[[:space:]]*//' -e '/^$/d' "$file" > "$tmp"
mv "$tmp" "$file"
echo "minified $file"
