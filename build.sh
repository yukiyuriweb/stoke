#!/bin/sh
# Build stoke into build/stoke; with --install, copy it to ~/.local/bin.
set -eu
cd "$(dirname "$0")"
version=$(git describe --tags --always --dirty 2>/dev/null || echo dev)
go build -trimpath -ldflags "-s -w -X main.version=$version" -o build/stoke .
echo "built build/stoke ($version)"
if [ "${1:-}" = "--install" ]; then
  mkdir -p "$HOME/.local/bin"
  # Replace the file rather than overwrite it in place: macOS caches the code
  # signature per file and kills a binary whose contents changed under it.
  rm -f "$HOME/.local/bin/stoke"
  cp build/stoke "$HOME/.local/bin/stoke"
  echo "installed $HOME/.local/bin/stoke"
fi
