// Copyright 2026, Pulumi Corporation.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package cmd

import (
	"context"

	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
)

type invokedCommandContextKey struct{}

type invokedCommand struct {
	command string
	flags   []string
}

// ContextWithInvokedCommand returns a context carrying the CLI command being run and the names of the flags
// that were set on it, for recording in the metadata of snapshots that the command edits manually.
func ContextWithInvokedCommand(ctx context.Context, command string, flags []string) context.Context {
	return context.WithValue(ctx, invokedCommandContextKey{}, invokedCommand{command: command, flags: flags})
}

// ManualEditMetadata returns the metadata to record on a snapshot that is being edited manually, based on the
// command stored in the context by ContextWithInvokedCommand. It returns nil if the context carries no command.
func ManualEditMetadata(ctx context.Context) *deploy.SnapshotManualEditMetadata {
	invoked, ok := ctx.Value(invokedCommandContextKey{}).(invokedCommand)
	if !ok {
		return nil
	}
	return &deploy.SnapshotManualEditMetadata{
		Command: invoked.command,
		Flags:   invoked.flags,
	}
}
