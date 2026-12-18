#!/usr/bin/env bash

set -euox pipefail

ROOT=$(git rev-parse --show-toplevel)

# Run the same conformance case or Go test pattern in every language and configuration.
# Without an argument, select all raw catalog names, excluding ordinary Test* tests.
TEST_PATTERN="${1:-^[a-z]}"

# We nearly always want the full output when developing tests.
export PULUMI_LANGUAGE_TEST_SHOW_FULL_OUTPUT=true

for LANGUAGE_DIR in \
    sdk/pcl/cmd/pulumi-language-pcl \
    sdk/go/pulumi-language-go \
    sdk/nodejs/cmd/pulumi-language-nodejs \
    sdk/python/cmd/pulumi-language-python; do
    (cd "$ROOT/$LANGUAGE_DIR" && go test . -v -count=1 -run "$TEST_PATTERN")
done
