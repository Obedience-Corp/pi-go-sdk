# pi-go-sdk - Modular Justfile
# Run `just` to see all available commands

set dotenv-load

mod build '.justfiles/build.just'
mod test '.justfiles/test.just'
mod coverage '.justfiles/coverage.just'
mod util '.justfiles/util.just'

PROJECT := "pi-go-sdk"
BIN_DIR := "./bin"
COVERAGE_DIR := "./coverage"

[private]
@default:
    @echo "pi-go-sdk"
    @echo "=========="
    @echo ""
    @just --list --unsorted

# Full pipeline: clean -> deps -> build -> test -> coverage
all: clean deps build-all test-all coverage-report

# Clean build artifacts
clean:
    just util clean

# Download dependencies
deps:
    just util deps

# Tidy the module
tidy:
    just util tidy

# Run linters (gofmt + go vet)
lint:
    just util lint

# Generate coverage report
coverage-report:
    just coverage report

# Release gate: lint, race, mock build, examples compile
gate: lint
    just test race
    just build all

[private]
build-all:
    just build all

[private]
test-all:
    just test all