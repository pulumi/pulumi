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

package display

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pulumi/pulumi/pkg/v3/backend/display/internal/terminal"
	"github.com/pulumi/pulumi/pkg/v3/channel"
	"github.com/pulumi/pulumi/pkg/v3/engine"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// printPermalinkNonInteractive prints an update's permalink prefaced with `View Live: `,
// or with opts.PermalinkLabel when set.
// This message is printed in non-interactive scenarios.
// In order to maintain backwards compatibility with older versions of the Automation API,
// the message is not changed for non-interactive scenarios.
func printPermalinkNonInteractive(out io.Writer, opts Options, permalink, prefix string) {
	label := "View Live"
	if opts.PermalinkLabel != "" {
		label = opts.PermalinkLabel
	}
	printPermalink(out, opts, label, permalink, prefix)
}

// printPermalinkInteractive prints an update's permalink prefaced with `View in Browser (Ctrl+O): `,
// or with opts.PermalinkLabel plus the Ctrl+O hint when set.
// This is printed in interactive scenarios that use the tree renderer.
func printPermalinkInteractive(term terminal.Terminal, opts Options, permalink, prefix string) {
	label := "View in Browser"
	if opts.PermalinkLabel != "" {
		label = opts.PermalinkLabel
	}
	printPermalink(term, opts, label+" (Ctrl+O)", permalink, prefix)
}

func printPermalink(out io.Writer, opts Options, message, permalink, prefix string) {
	if !opts.SuppressPermalink && permalink != "" {
		// Print a URL at the beginning of the update pointing to the Pulumi Service.
		headline := prefix +
			colors.SpecHeadline + message + ": " +
			colors.Underline + colors.BrightBlue + permalink +
			colors.Reset + "\n\n"
		fmt.Fprint(out, opts.Color.Colorize(headline))
	}
}

// stampEvents stamps each event with a sequence number and a timestamp, this is to ensure consistent
// timestamps between the events written to event log files and the events displayed in the terminal.
func stampEvents(events <-chan engine.Event) <-chan engine.StampedEvent {
	stampedEvents := make(chan engine.StampedEvent)
	go func() {
		var sequence int
		for e := range events {
			recordProviderVersion(e)
			timestamp := int(time.Now().Unix())
			stampedEvents <- engine.StampedEvent{Event: e, Sequence: sequence, Timestamp: timestamp}
			sequence++
		}
		close(stampedEvents)
	}()
	return stampedEvents
}

// ShowEvents reads events from the `events` channel until it is closed, displaying each event as
// it comes in. Once all events have been read from the channel and displayed, it closes the `done`
// channel so the caller can await all the events being written.
func ShowEvents(
	op string, action apitype.UpdateKind, stack tokens.StackName, proj tokens.PackageName,
	permalink string, events <-chan engine.Event, done chan<- bool, opts Options, isPreview bool,
) {
	// As we show events we need to stamp them with a sequence number and a timestamp, this is so we get
	// consistent timestamps written in both startEventLogger and ShowJSONEvents. If we feed these two
	// separate functions the raw `engine.Event` channel to do their own timestamping we can end up with
	// timestamp differences.
	stampedEvents := stampEvents(events)

	if opts.EventLogPath != "" {
		stampedEvents, done = startEventLogger(stampedEvents, done, opts)
	}

	// Need to filter the engine events here to exclude any internal events.
	stampedEvents = channel.FilterRead(stampedEvents, func(e engine.StampedEvent) bool {
		return !e.Internal()
	})

	streamPreview := env.EnableStreamingJSONPreview.Value()

	// If we're in non-preview JSON display mode we need to show the stamped events, for anything else we need
	// to show the raw events. We work out here if we're transforming the stamped events back to raw events so
	// that we can consistently use `rawEvents` in both `ShowPreviewDigest` and the non-json display modes. We
	// can't always create rawEvents because if we're in ShowJSONEvents we'll have two consumers competing for
	// the stamped events.
	var rawEvents <-chan engine.Event
	if !opts.JSONDisplay || (isPreview && !streamPreview) {
		ch := make(chan engine.Event)
		go func() {
			for e := range stampedEvents {
				ch <- e.Event
			}
			close(ch)
		}()
		rawEvents = ch
	}

	if opts.JSONDisplay {
		if isPreview && !streamPreview {
			ShowPreviewDigest(rawEvents, done, opts)
		} else {
			ShowJSONEvents(stampedEvents, done, opts)
		}
		return
	}

	if opts.SummaryJSON {
		// `--output json` mode: stdout must contain only the summary JSON line.
		// Suppress all human-readable output (permalinks, progress, diffs); the
		// tap drains the event stream and emits the summary on stdout when the
		// SummaryEvent arrives.
		tapped := tapSummaryJSON(rawEvents, opts)
		go func() {
			defer close(done)
			for e := range tapped {
				if e.Type == engine.CancelEvent {
					return
				}
			}
		}()
		return
	}

	if opts.Type != DisplayProgress {
		printPermalinkNonInteractive(os.Stdout, opts, permalink, "")
	}

	switch opts.Type {
	case DisplayDiff:
		ShowDiffEvents(op, rawEvents, done, opts)
	case DisplayProgress:
		ShowProgressEvents(op, action, stack, proj, permalink, rawEvents, done, opts, isPreview)
	default:
		contract.Failf("Unknown display type %d", opts.Type)
	}
}

func logJSONEvent(encoder *json.Encoder, event engine.StampedEvent, opts Options) error {
	apiEvent, err := ConvertEngineEvent(event.Event, false /* showSecrets */)
	if err != nil {
		return err
	}

	apiEvent.Sequence = event.Sequence
	apiEvent.Timestamp = event.Timestamp
	// If opts.Color == "never" (i.e. NO_COLOR is specified or --color=never), clean up the color directives
	// from the emitted events.
	if opts.Color == colors.Never {
		switch {
		case apiEvent.DiagnosticEvent != nil:
			apiEvent.DiagnosticEvent.Message = colors.Never.Colorize(apiEvent.DiagnosticEvent.Message)
			apiEvent.DiagnosticEvent.Prefix = colors.Never.Colorize(apiEvent.DiagnosticEvent.Prefix)
			apiEvent.DiagnosticEvent.Color = string(colors.Never)
		case apiEvent.StdoutEvent != nil:
			apiEvent.StdoutEvent.Message = colors.Never.Colorize(apiEvent.StdoutEvent.Message)
			apiEvent.StdoutEvent.Color = string(colors.Never)
		case apiEvent.PolicyEvent != nil:
			apiEvent.PolicyEvent.Message = colors.Never.Colorize(apiEvent.PolicyEvent.Message)
			apiEvent.PolicyEvent.Color = string(colors.Never)
		}
	}

	return encoder.Encode(apiEvent)
}

func startEventLogger(
	events <-chan engine.StampedEvent, done chan<- bool, opts Options,
) (<-chan engine.StampedEvent, chan<- bool) {
	if after, ok := strings.CutPrefix(opts.EventLogPath, "tcp://"); ok {
		addr := after
		conn, err := grpc.NewClient(addr, append(rpcutil.AuthDialOptions(rpcutil.ProcessRunToken()),
			grpc.WithTransportCredentials(insecure.NewCredentials()))...)
		if err != nil {
			logging.V(7).Infof("could not connect to event log server: %v", err)
			return events, done
		}

		client := pulumirpc.NewEventsClient(conn)

		stream, err := client.StreamEvents(context.TODO())
		if err != nil {
			logging.V(7).Infof("failed to start event stream: %v", err)
			return events, done
		}

		outEvents, outDone := make(chan engine.StampedEvent), make(chan bool)
		go func() {
			defer close(done)

			for e := range events {
				var buf bytes.Buffer
				encoder := json.NewEncoder(&buf)
				encoder.SetEscapeHTML(false)
				err := logJSONEvent(encoder, e, opts)
				if err != nil {
					logging.V(7).Infof("failed to convert event: %v", err)
				} else {
					err = stream.Send(&pulumirpc.EventRequest{
						Event: buf.String(),
					})
					if err != nil {
						logging.V(7).Infof("failed to send event: %v", err)
					}
				}

				outEvents <- e

				if e.Type == engine.CancelEvent {
					break
				}
			}

			_, err = stream.CloseAndRecv()
			if err != nil {
				logging.V(7).Infof("failed to close event stream: %v", err)
			}

			close(outEvents)
			<-outDone
		}()

		return outEvents, outDone
	}
	// Before moving further, attempt to open the log file.
	//
	// Try setting O_APPEND to see if that helps with the malformed reads we've been seeing in automation api:
	// https://github.com/pulumi/pulumi/issues/6768
	logFile, err := os.OpenFile(opts.EventLogPath, os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND, 0o666)
	if err != nil {
		logging.V(7).Infof("could not create event log: %v", err)
		return events, done
	}

	outEvents, outDone := make(chan engine.StampedEvent), make(chan bool)
	go func() {
		defer close(done)
		defer contract.IgnoreClose(logFile)

		encoder := json.NewEncoder(logFile)
		encoder.SetEscapeHTML(false)
		for e := range events {
			if err = logJSONEvent(encoder, e, opts); err != nil {
				logging.V(7).Infof("failed to log event: %v", err)
			}

			outEvents <- e

			if e.Type == engine.CancelEvent {
				break
			}
		}

		close(outEvents)
		<-outDone
	}()

	return outEvents, outDone
}

type nopSpinner struct{}

func (s *nopSpinner) Tick() {
}

func (s *nopSpinner) Reset() {
}

// isRootStack returns true if the step pertains to the rootmost stack component.
func isRootStack(step engine.StepEventMetadata) bool {
	return isRootURN(step.URN)
}

func isRootURN(urn resource.URN) bool {
	return urn != "" && urn.QualifiedType() == resource.RootStackType
}

// shouldShow returns true if a step should show in the output.
func shouldShow(step engine.StepEventMetadata, opts Options) bool {
	// For certain operations, whether they are tracked is controlled by flags (to cut down on superfluous output).
	if step.Op == deploy.OpSame {
		// If the op is the same, it is possible that the resource's metadata changed.  In that case, still show it.
		if step.Old.Protect != step.New.Protect {
			return true
		}
		return opts.ShowSameResources
	}

	// For non-logical replacement operations, only show them during progress-style updates (since this is integrated
	// into the resource status update), or if it is requested explicitly (for diffs and JSON outputs).
	if !opts.ShowReplacementSteps {
		if (opts.Type == DisplayDiff || opts.JSONDisplay) && !step.Logical && deploy.IsReplacementStep(step.Op) {
			return false
		}
	}

	// Otherwise, default to showing the operation.
	return true
}

func fprintIgnoreError(w io.Writer, a ...any) {
	_, err := fmt.Fprint(w, a...)
	contract.IgnoreError(err)
}

// escapeURN escapes URNs to make them safe for display.
// URNs can contain characters that can't be displayed, we use `QuoteToGraphic`
// to escape these so they can be safely displayed.
func escapeURN(urn string) string {
	name := strconv.QuoteToGraphic(urn)
	name = name[1 : len(name)-1] // Trim the outer quotes from `QuoteToGraphic`
	// QuoteToGraphic escapes double quotes, but we don't want that, unescape them.
	name = strings.ReplaceAll(name, "\\\\", "\\") // Unescape backslashes ...
	name = strings.ReplaceAll(name, "\\\"", "\"") // ... then unescape quotes
	return name
}
