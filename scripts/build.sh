#!/bin/sh
# Build static agent binaries for every supported architecture, plus the
# controller for the host arch. Output goes to ./dist.
set -eu
cd "$(dirname "$0")/.."
mkdir -p dist

# Build both binaries for every arch with a consistent <name>-<arch> naming so
# the installers can download the right one.
for pair in linux/amd64 linux/arm64 linux/arm; do
	GOOS=${pair%/*}
	GOARCH=${pair#*/}
	name=$GOARCH
	[ "$GOARCH" = arm ] && name=armv7 # match installer naming
	for bin in agent controller; do
		out="dist/fleet-${bin}-${name}"
		echo ">> building $out"
		CGO_ENABLED=0 GOOS=$GOOS GOARCH=$GOARCH GOARM=7 \
			go build -ldflags="-s -w" -o "$out" "./cmd/${bin}"
	done
done

echo ">> done:"
ls -lh dist
