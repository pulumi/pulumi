// Copyright 2016, Pulumi Corporation.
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

package trace

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
)

func NewViewTraceCmd() *cobra.Command {
	var port int
	cmd := &cobra.Command{
		Use:   "view-trace",
		Short: "Display a trace from the Pulumi CLI",
		Long: "Display a trace from the Pulumi CLI.\n" +
			"\n" +
			"This command is used to display execution traces collected by a prior\n" +
			"invocation of the Pulumi CLI.\n" +
			"\n" +
			"This command loads trace data from the indicated file and starts a\n" +
			"webserver to display the trace. By default, this server will listen\n" +
			"port 8008; the --port flag can be used to change this if necessary.",
		Hidden: !env.DebugCommands.Value(),
		RunE: func(cmd *cobra.Command, args []string) error {
			// TODO: the appdash trace viewer (github.com/pulumi/appdash/traceapp) renders its pages with
			// html/template. Executing any template stops the linker from removing unused methods, which adds tens
			// of megabytes to the binary, so the viewer is disabled here. To bring it back without that cost, move
			// the viewer into a separate binary, or convert the trace with `pulumi convert-trace` and open it in an
			// external viewer.
			return errors.New("view-trace is disabled in this build; use `pulumi convert-trace` and an external viewer")
		},
	}

	constrictor.AttachArguments(cmd, &constrictor.Arguments{
		Arguments: []constrictor.Argument{{Name: "trace-file"}},
		Required:  1,
	})

	cmd.PersistentFlags().IntVar(&port, "port", 8008,
		"the port the trace viewer will listen on")

	return cmd
}
