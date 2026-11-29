#!/usr/bin/env bash
# sbin/build.sh — build the SenseScrub CLI binary
#
# Thin wrapper over `make cli`. Produces ./bin/sensesearch. No engine logic
# lives here; the Makefile is the single source of truth for build flags.
set -euo pipefail

cd "$(dirname "$0")/.."

TARGET="${1:-cli}"   # cli (default) | all | plugins-demo-native
echo "==> make $TARGET"
make "$TARGET"

echo "==> artifacts:"
ls -lh bin/ 2>/dev/null || echo "(bin/ empty)"
