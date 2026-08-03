#!/bin/sh
# Writes a page of sample content into the requested output directory.
set -e
dst="$1"
title="${2:-Sample page}"
mkdir -p "$dst"
cat > "$dst/hello.html" <<EOF
<!doctype html>
<html><body><h1>$title</h1></body></html>
EOF
echo "wrote sample content to $dst"
