#!/bin/sh
# Build static agent binaries for every supported architecture, plus the
# controller for the host arch. Output goes to ./dist.
set -eu
cd "$(dirname "$0")/.."
mkdir -p dist

echo ">> building agents"
for pair in linux/amd64 linux/arm64 linux/arm; do
	GOOS=${pair%/*}
	GOARCH=${pair#*/}
	# Match installer naming: armv7 instead of arm.
	name=$GOARCH
	[ "$GOARCH" = arm ] && name=armv7
	out="dist/fleet-agent-${name}"
	echo "   $out"
	CGO_ENABLED=0 GOOS=$GOOS GOARCH=$GOARCH GOARM=7 \
		go build -ldflags="-s -w" -o "$out" ./cmd/agent
done

echo ">> building controller (host arch)"
CGO_ENABLED=0 go build -ldflags="-s -w" -o dist/fleet-controller ./cmd/controller

echo ">> done:"
ls -lh dist
