.PHONY: build dist run-controller clean vet

# Local build for the host arch (quick dev loop).
build:
	CGO_ENABLED=0 go build -ldflags="-s -w" -o dist/fleet-controller ./cmd/controller
	CGO_ENABLED=0 go build -ldflags="-s -w" -o dist/fleet-agent ./cmd/agent

# Multi-arch release binaries (agents + controller) into ./dist.
dist:
	./scripts/build.sh

vet:
	go vet ./...

# Run the controller locally with controller.env loaded.
run-controller:
	@set -a; . ./controller.env; set +a; go run ./cmd/controller

clean:
	rm -rf dist
