default:
    @just --list

# Build ax and install it into ~/.bin
install:
    go build -ldflags "-X github.com/davidpdrsn/ax/internal/cli.version=$(git rev-parse --short HEAD 2>/dev/null || echo dev)" -o "$HOME/.bin/ax" ./cmd/ax

# Format check, vet, lint and test
check:
    test -z "$(gofmt -l .)" || (gofmt -l . && exit 1)
    go vet ./...
    golangci-lint run
    go test ./...

# Build with nix. path: makes nix see files that git doesn't track yet.
nix-build:
    nix build "path:$PWD"

# Update nix/vendor-hash after changing dependencies in go.mod
fix-hash:
    #!/usr/bin/env bash
    set -euo pipefail
    old=$(cat nix/vendor-hash)
    echo "sha256-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=" > nix/vendor-hash
    hash=$(nix build "path:$PWD" --no-link 2>&1 | sed -n 's/.*got: *\(sha256-[^ ]*\).*/\1/p' | head -n1 || true)
    if [ -z "$hash" ]; then
        echo "$old" > nix/vendor-hash
        echo "nix build didn't report a hash mismatch. Run 'just nix-build' to see why." >&2
        exit 1
    fi
    echo "$hash" > nix/vendor-hash
    nix build "path:$PWD" --no-link
    echo "nix/vendor-hash is now $hash"
