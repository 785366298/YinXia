#!/bin/sh
set -eu
cd "$(dirname "$0")"
export GOPROXY=off GOTOOLCHAIN=local GOENV=off
export GOFLAGS=-buildvcs=false
export GOCACHE="$PWD/.gocache" GOPATH="$PWD/.gopath"
export TMPDIR="$PWD/.tmp" GOTMPDIR="$PWD/.tmp"
export HOME="$TMPDIR" XDG_CONFIG_HOME="$TMPDIR/config"
mkdir -p "$TMPDIR"
test -f rsrc_windows_amd64.syso || { echo "Missing rsrc_windows_amd64.syso" >&2; exit 1; }
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o YinXia.exe .
