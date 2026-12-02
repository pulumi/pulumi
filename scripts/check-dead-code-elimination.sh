#!/usr/bin/env bash
# Copyright 2026, Pulumi Corporation.
#
# Fails if the pulumi CLI reaches a function that calls reflect.Value.Method/MethodByName (or the reflect.Type
# equivalents) with a name that isn't a compile-time constant. When that happens, the linker has to keep every
# exported method of every type that might be called that way, which adds ~28MB to the binary. The usual culprit is
# executing a text/template or html/template.
set -euo pipefail

cd "$(dirname "$0")/../pkg"

deps=$(mktemp)
trap 'rm -f "$deps" pulumi-dce-check' EXIT

go build -tags "grpcnotrace disable_grpc_modules" -ldflags "-dumpdep" -o pulumi-dce-check ./cmd/pulumi 2>"$deps"

sinks=$(grep '<ReflectMethod> ->' "$deps" | sed 's/ <ReflectMethod>.*//' | sort -u || true)
if [ -n "$sinks" ]; then
  echo "error: these functions disable the linker's dead code elimination of methods:" >&2
  echo "$sinks" | sed 's/^/  /' >&2
  echo "Find out what reaches them with 'go build -ldflags=-dumpdep' and remove that use." >&2
  exit 1
fi
echo "Dead code elimination is enabled for the pulumi CLI."
