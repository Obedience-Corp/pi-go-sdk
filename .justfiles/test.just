# Test Commands
# Run `just test` to see all test commands

set dotenv-load

PROJECT_DIR := justfile_directory()

[private]
@default:
    @echo "Test Commands"
    @echo "============="
    @just --list --justfile {{ source_file() }}

# Run all unit tests
all:
    @echo "Testing all packages..."
    cd {{ PROJECT_DIR }} && go test ./...
    @echo "Tests complete"

# Run tests in an isolated Go container (filesystem-mutation-safe gate)
container GO_VERSION="1.26":
    #!/usr/bin/env bash
    set -euo pipefail
    docker run --rm \
        -e GOFLAGS=-buildvcs=false \
        -v "{{ PROJECT_DIR }}:/src" \
        -w /src \
        "golang:{{ GO_VERSION }}-bookworm" \
        sh -c 'set -eu; test -z "$(gofmt -l .)"; go vet ./...; go test ./...; go test -race ./pkg/pi/...; go build ./examples/...'

# Run core library tests
lib:
    @echo "Testing core library..."
    cd {{ PROJECT_DIR }} && go test ./pkg/pi
    @echo "Core library tests complete"

# Run dangerous package tests
dangerous:
    @echo "Testing dangerous package..."
    cd {{ PROJECT_DIR }} && go test ./pkg/pi/dangerous
    @echo "Dangerous package tests complete"

# Run tests with race detection
race:
    @echo "Running tests with race detection..."
    cd {{ PROJECT_DIR }} && go test -race ./pkg/pi/...
    @echo "Race detection tests complete"

# Run tests verbosely
verbose:
    cd {{ PROJECT_DIR }} && go test -v ./pkg/pi/...

# Verify examples compile
examples:
    @echo "Compiling examples (build-only)..."
    cd {{ PROJECT_DIR }} && go build ./examples/...
    @echo "All examples compile"