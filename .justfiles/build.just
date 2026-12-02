# Build Commands
# Run `just build` to see all build commands

PROJECT_DIR := justfile_directory()
BIN_DIR := PROJECT_DIR / "bin"

[private]
@default:
    @echo "Build Commands"
    @echo "=============="
    @just --list --justfile {{ source_file() }}

# Build everything (library + dangerous + mock + examples)
all: lib dangerous mock examples

# Build core library
lib:
    @echo "Building core library..."
    cd {{ PROJECT_DIR }} && go build ./pkg/pi
    @echo "Core library built"

# Build dangerous subpackage
dangerous:
    @echo "Building dangerous subpackage..."
    cd {{ PROJECT_DIR }} && go build ./pkg/pi/dangerous
    @echo "Dangerous subpackage built"

# Build the mock pi binary used for manual protocol runs
mock:
    @echo "Building mock pi binary..."
    @mkdir -p {{ PROJECT_DIR }}/test/mockpi/bin
    cd {{ PROJECT_DIR }} && go build -o test/mockpi/bin/pi-mock ./test/mockpi
    @echo "Built: test/mockpi/bin/pi-mock"

# Build all examples
examples:
    @echo "Compiling examples (build-only)..."
    cd {{ PROJECT_DIR }} && go build ./examples/...
    @echo "All examples compile"