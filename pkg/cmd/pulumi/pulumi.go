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

package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/opentracing/opentracing-go"

	"github.com/blang/semver"
	"github.com/djherbis/times"
	"github.com/google/uuid"
	"github.com/moby/term"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/pulumi/pulumi/pkg/v3/backend"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/about"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/agent"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/agentauth"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/auth"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cancel"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/clispec"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cloud"
	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/completion"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/config"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/console"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/convert"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/delivery"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/deployment"
	cmdDo "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/do"
	cmdEnv "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/env"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/events"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/hints"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/insights"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/install"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/logs"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/markdown"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/neo"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/notifications"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/operations"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/org"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/packagecmd"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/plugin"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/policy"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/project"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/project/newcmd"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/rattler"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/schema"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/skill"
	cmdStack "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/stack"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/state"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/templatecmd"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/trace"
	cmdVersion "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/version"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/whoami"
	backendlogging "github.com/pulumi/pulumi/pkg/v3/logging"
	"github.com/pulumi/pulumi/pkg/v3/util/tracing"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/agentdetect"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	declared "github.com/pulumi/pulumi/sdk/v3/go/common/util/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/httputil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/version"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	oteltrace "go.opentelemetry.io/otel/trace"
)

type commandGroup struct {
	Name     string
	Commands []*cobra.Command
}

func (c *commandGroup) commandWidth() int {
	width := 0
	for _, com := range c.Commands {
		if com.Hidden {
			continue
		}
		newWidth := len(com.Name())
		if newWidth > width {
			width = newWidth
		}
	}
	return width
}

func displayCommands(w io.Writer, cgs []commandGroup) {
	width := 0
	for _, cg := range cgs {
		newWidth := cg.commandWidth()
		if newWidth > width {
			width = newWidth
		}
	}

	for _, cg := range cgs {
		if cg.commandWidth() == 0 {
			continue
		}
		fmt.Fprintf(w, "%s:\n", cg.Name)
		for _, com := range cg.Commands {
			if com.Hidden {
				continue
			}
			spacing := strings.Repeat(" ", width-len(com.Name()))
			fmt.Fprintln(w, "  "+com.Name()+spacing+strings.Repeat(" ", 8)+com.Short)
		}
		fmt.Fprintln(w)
	}
}

func setCommandGroups(cmd *cobra.Command, rootCgs []commandGroup) {
	for _, cg := range rootCgs {
		for _, com := range cg.Commands {
			cmd.AddCommand(com)
		}
	}

	cmd.SetHelpFunc(func(c *cobra.Command, args []string) {
		w := c.OutOrStdout()
		header := c.Long
		if header == "" {
			header = c.Short
		}

		if header != "" {
			fmt.Fprintln(w, strings.TrimSpace(header))
			fmt.Fprintln(w)
		}

		if c != cmd.Root() {
			fmt.Fprint(w, c.UsageString())
			return
		}

		fmt.Fprintln(w, "Usage:")
		fmt.Fprintln(w, "  pulumi [command]")
		fmt.Fprintln(w)

		displayCommands(w, rootCgs)

		fmt.Fprintln(w, "Flags:")
		fmt.Fprintln(w, cmd.Flags().FlagUsages())

		fmt.Fprintln(w, "Use `pulumi [command] --help` for more information about a command.")
	})
}

type loggingWriter struct{}

func (loggingWriter) Write(bytes []byte) (int, error) {
	slog.Info(string(bytes))
	return len(bytes), nil
}

func parseRootPersistentFlags(rootPersistent *pflag.FlagSet, args []string) {
	pf := pflag.NewFlagSet("", pflag.ContinueOnError)
	pf.ParseErrorsAllowlist.UnknownFlags = true
	pf.AddFlagSet(rootPersistent)
	// pflag aborts Parse with ErrHelp on an undeclared --help/-h, dropping every flag after it.
	// Declaring help keeps parsing going so e.g. `--help --otel-traces ...` still sees --otel-traces.
	if pf.Lookup("help") == nil {
		pf.BoolP("help", "h", false, "")
	}
	_ = pf.Parse(args)
}

// NewPulumiCmd creates a new Pulumi Cmd instance. Its commands offer hints to hm, which may be nil to offer none.
var registerRSSSampler = sync.OnceFunc(func() {
	cmdutil.RegisterSampler(100*time.Millisecond, sampleRSS)
})

func sampleRSS(ctx context.Context, sink cmdutil.MetricsReporter) error {
	sample, err := cmdutil.MeasureRSS(ctx)
	if err != nil {
		return err
	}
	sink.GaugeInt64("pulumi.cli.rss", "By", sample.Self.Bytes)
	if sample.Complete {
		sink.GaugeInt64("pulumi.cli.descendants.rss", "By", sample.DescendantBytes)
		sink.GaugeInt64("pulumi.cli.total.rss", "By", sample.Self.Bytes+sample.DescendantBytes)
	}
	for _, process := range sample.Descendants {
		attrs := []attribute.KeyValue{
			attribute.Int("process.pid", process.PID),
			attribute.String("pulumi.process.start_id", strconv.FormatUint(process.Start, 10)),
		}
		if process.Name != "" {
			attrs = append(attrs, attribute.String("process.executable.name", process.Name))
		}
		sink.LocalGaugeInt64("pulumi.cli.descendant.rss", "By", process.Bytes, attrs...)
	}
	return nil
}

func NewPulumiCmd(hm *hints.Manager) (*cobra.Command, func()) {
	helpers := cmdBackend.DefaultLoginManager.CredentialHelperSession()
	var cwd string
	var logFlow bool
	var logToStderr bool
	var tracingFlag string
	var tracingHeaderFlag string
	var otelTracesFlag string
	var otelMetricsFlag string
	var profiling string
	var stopSamplers func() error
	var metricsInitialized bool
	var verbose int
	var color string
	var memProfileRate int
	var rootSpan oteltrace.Span
	var autoLogger *backendlogging.Logger

	processStartTime := time.Now()
	invocationID := uuid.NewString()

	updateCheckResult := make(chan *updateCheckResult)
	pendingNotifications := func() []notifications.Notification { return nil }

	var cmd *cobra.Command
	cleanup := func() {
		if stopSamplers != nil {
			if err := stopSamplers(); err != nil {
				slog.Warn("could not finish sampling metrics", "err", err)
			}
		}
		if metricsInitialized {
			if err := cmdutil.CloseOtelMetrics(); err != nil {
				slog.Warn("could not close OpenTelemetry metrics", "err", err)
			}
		}

		// Logger.Close is a no-op when autoLogger is nil.
		if err := autoLogger.Close(); err != nil {
			slog.Info("automatic log close error", "err", err)
		}
		logging.Flush()
		cmdutil.CloseTracing()

		if rootSpan != nil {
			rootSpan.End()
		}
		cmdutil.CloseOtelTracing()

		if logging.Verbose > 0 && !logging.LogToStderr {
			logFile, err := logging.GetLogfilePath()
			if err != nil {
				slog.Warn("could not find the log file", "err", err)
				logging.Flush()
			} else {
				fmt.Fprintf(cmd.ErrOrStderr(), "The log file for this run is at %s\n", logFile)
			}
		}

		if profiling != "" {
			if err := cmdutil.CloseProfiling(profiling); err != nil {
				slog.Warn("could not close profiling", "err", err)
			}
		}
	}

	// We run this method for its side-effects. On windows, this will enable the windows terminal
	// to understand ANSI escape codes.
	_, _, _ = term.StdStreams()

	cmd = &cobra.Command{
		Use:           "pulumi",
		Short:         "Pulumi command line",
		Version:       version.Version,
		SilenceErrors: true,
		SilenceUsage:  true,
		Long: "Pulumi - Modern Infrastructure as Code\n" +
			"\n" +
			"To begin working with Pulumi, run the `pulumi new` command:\n" +
			"\n" +
			"    $ pulumi new\n" +
			"\n" +
			"This will prompt you to create a new project for your cloud and language of choice.\n" +
			"\n" +
			"The most common commands from there are:\n" +
			"\n" +
			"    - pulumi up       : Deploy code and/or resource changes\n" +
			"    - pulumi stack    : Manage instances of your project\n" +
			"    - pulumi config   : Alter your stack's configuration or secrets\n" +
			"    - pulumi destroy  : Tear down your stack's resources entirely\n" +
			"\n" +
			"For more information, please visit the project page: https://www.pulumi.com/docs/",
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			// If we fail before we start the async update check, go ahead and close the
			// channel since we know it will never receive a value.
			var waitForUpdateCheck bool
			defer func() {
				if !waitForUpdateCheck {
					close(updateCheckResult)
				}
			}()

			// Commands like `pulumi do` set DisableFlagParsing on themselves so they can
			// build a dynamic flag tree from a provider's schema. cobra skips flag parsing
			// entirely for such commands, which means our root persistent flag variables
			// (--color, --cwd, --tracing, --otel-traces, ...) are still at their defaults
			// when this PersistentPreRunE runs, so all the flag-dependent init below is
			// skipped. Parse what we can ourselves before continuing.
			if cmd.DisableFlagParsing {
				parseRootPersistentFlags(cmd.Root().PersistentFlags(), args)
			}

			// Don't mix hints into machine-readable output. Commands that parse their own flags, like `pulumi do`, may
			// write JSON without cobra knowing, so they show no hints either.
			if cmd.DisableFlagParsing || isJSONOutput(cmd) {
				hm.Suppress()
			}

			commandPath := strings.TrimSpace(strings.TrimPrefix(cmd.CommandPath(), "pulumi"))
			client.SetUserAgentCommand(commandPath)
			client.SetUserAgentAIAgent(agentdetect.Detect(os.Getenv))

			// For all commands, attempt to grab out the --color value provided so we
			// can set the GlobalColorization value to be used by any code that doesn't
			// get DisplayOptions passed in.
			cmdFlag := cmd.Flag("color")
			if cmdFlag != nil {
				err := cmdutil.SetGlobalColorization(cmdFlag.Value.String())
				if err != nil {
					return err
				}
			}

			if cwd != "" {
				if err := os.Chdir(cwd); err != nil {
					return err
				}
			}

			logging.InitLogging(logToStderr, verbose, logFlow)

			// Start automatic logging. At this point we don't have a stack
			// or secrets manager, so logs will be gzip-compressed (not
			// encrypted). Engine operations may upgrade to encrypted logging
			// when a secrets manager becomes available.
			var logErr error
			autoLogger, logErr = backendlogging.StartLogging(cmd.Context(), nil /* sm */, commandPath)
			if logErr != nil {
				slog.Info("automatic logging unavailable", "err", logErr)
			}

			cmdutil.InitTracing("pulumi-cli", "pulumi", tracingFlag)

			authMode, err := rpcutil.AuthModeFromEnv()
			if err != nil {
				return err
			}
			if err := cmdutil.InitOtelReceiver(otelTracesFlag, &backendlogging.SlogLogExporter{},
				rpcutil.AuthServerInterceptors(rpcutil.ProcessRunToken(), authMode)...); err != nil {
				slog.Info("failed to initialize OTLP receiver", "err", err)
			}

			ctx := cmd.Context()
			if cmdutil.IsTracingEnabled() {
				if cmdutil.TracingRootSpan != nil {
					ctx = opentracing.ContextWithSpan(ctx, cmdutil.TracingRootSpan)
				}

				// This is used to control the contents of the tracing header.
				tracingHeader := os.Getenv("PULUMI_TRACING_HEADER")
				if tracingHeaderFlag != "" {
					tracingHeader = tracingHeaderFlag
				}

				tracingOptions := tracing.Options{
					PropagateSpans: true,
					TracingHeader:  tracingHeader,
				}
				ctx = tracing.ContextWithOptions(ctx, tracingOptions)
			}

			metadata := getCLIMetadata(cmd, os.Environ(), args)
			slog.InfoContext(ctx, "CLI Metadata", "metadata", metadata)

			metricsRequested := otelMetricsFlag != ""
			if cmdutil.IsOTelEnabled() {
				tracer := otel.Tracer("pulumi-cli")

				if traceparent := os.Getenv("TRACEPARENT"); traceparent != "" {
					carrier := propagation.MapCarrier{"traceparent": traceparent}
					ctx = otel.GetTextMapPropagator().Extract(ctx, carrier)
				}

				ctx, rootSpan = cmdutil.StartSpan(ctx, tracer, "pulumi",
					oteltrace.WithTimestamp(processStartTime),
					oteltrace.WithAttributes(attribute.String("pulumi.cli.invocation_id", invocationID)))

				for k, v := range metadata {
					rootSpan.SetAttributes(attribute.String("cli."+strings.ToLower(k), v))
				}

				// Remap legacy OpenTracing spans into this Otel trace, so everything appears in a single trace.
				sc := rootSpan.SpanContext()
				cmdutil.SetAppDashTraceParent(sc.TraceID(), sc.SpanID())
			}
			ctx = cmdutil.ContextWithProcessStartTime(ctx, processStartTime)
			ctx = httpstate.ContextWithAgentCredentialUse(ctx)
			ctx = httpstate.ContextWithCommandName(ctx, cmd.CommandPath())
			ctx = cmdCmd.ContextWithInvokedCommand(ctx, cmd.CommandPath(), changedFlagNames(cmd))
			cmd.SetContext(ctx)

			cmdutil.InitPprofServer(ctx)

			if logging.Verbose >= 11 {
				slog.Warn("log level 11 will print sensitive information such as api tokens and request headers")
			}

			// The gocloud drivers use the log package to write logs, which by default just writes to stdout. This overrides
			// that so that log messages go to the logging package that we use everywhere else instead.
			loggingWriter := &loggingWriter{}
			log.SetOutput(loggingWriter)

			ver, err := semver.ParseTolerant(version.Version)
			if err != nil {
				slog.InfoContext(ctx, "error parsing current version", "err", err)
			} else {
				slog.Info("Pulumi", "version", ver.String())
			}

			if profiling != "" {
				if err := cmdutil.InitProfiling(profiling, memProfileRate); err != nil {
					slog.WarnContext(ctx, "could not initialize profiling", "err", err)
				}
			}

			if metricsRequested || profiling != "" {
				attrs := []attribute.KeyValue{attribute.Int("pulumi.cli.pid", os.Getpid())}
				if start, err := cmdutil.CurrentProcessStartID(); err == nil {
					attrs = append(attrs, attribute.String("pulumi.cli.start_id", strconv.FormatUint(start, 10)))
				}
				if metricsRequested {
					if err := cmdutil.InitOtelMetrics(ctx, otelMetricsFlag, invocationID, attrs...); err != nil {
						slog.WarnContext(ctx, "could not initialize OpenTelemetry metrics", "err", err)
					} else {
						metricsInitialized = cmdutil.IsOTelMetricsEnabled()
					}
				}
				if metricsInitialized || profiling != "" {
					registerRSSSampler()
					stopSamplers = cmdutil.StartSamplers(ctx, profiling != "", attrs...)
				}
			}

			if env.SkipUpdateCheck.Value() {
				slog.InfoContext(ctx, "skipping update check")
			} else {
				// Run the version check in parallel so that it doesn't block executing the command.
				// If there is a new version to report, we will do so after the command has finished.
				waitForUpdateCheck = true
				go func() {
					updateCheckResult <- checkForUpdate(ctx, client.PulumiCloudURL, metadata)
					close(updateCheckResult)
				}()
			}

			if !env.HideNotifications.Value() && !cmdutil.DisableInteractive &&
				notifications.ShownAfter(cmd.CommandPath()) {
				pendingNotifications = notifications.Start(ctx, notifications.StaticURL)
			}

			return nil
		},
		PersistentPostRun: func(cmd *cobra.Command, args []string) {
			agentauth.MaybePrintClaimWarning(cmd.Context(), cmd.ErrOrStderr())

			if wd, err := os.Getwd(); err == nil {
				hm.OfferAgentSkillsForAgents(wd)
			}

			// Before exiting, if there is a new version of the CLI available, print it out.
			jsonFlag := cmd.Flag("json")
			isJSON := jsonFlag != nil && jsonFlag.Value.String() == "true"

			if !isJSON {
				select {
				case result, ok := <-updateCheckResult:
					if ok && result != nil {
						cmdutil.Diag().Warningf(result.diag)
						err := cacheVersionInfo(result.versionInfo)
						if err != nil {
							slog.Info("failed to cache version info", "err", err)
						}
					}
				default:
					// The version didn't make it in time, so don't block the user
				}

				// Show at most one message besides the update check, preferring a notification, which can
				// carry a warning or an error, over a hint.
				if notifications.Print(cmdutil.Diag(), pendingNotifications(), version.Version) {
					hm.Suppress()
				}
			}
		},
	}

	cmd.SetVersionTemplate("{{.Version}}\n")

	cmd.PersistentFlags().StringVarP(&cwd, "cwd", "C", "",
		"Run pulumi as if it had been started in another directory")
	cmd.PersistentFlags().BoolVarP(&cmdutil.Emoji, "emoji", "e", runtime.GOOS == "darwin",
		"Enable emojis in the output")
	cmd.PersistentFlags().BoolVarP(&cmdutil.FullyQualifyStackNames, "fully-qualify-stack-names", "Q", false,
		"Show fully-qualified stack names")
	cmd.PersistentFlags().BoolVar(&backend.DisableIntegrityChecking, "disable-integrity-checking", false,
		"Disable integrity checking of checkpoint files")
	cmd.PersistentFlags().BoolVar(&logFlow, "logflow", false,
		"Flow log settings to child processes (like plugins)")
	cmd.PersistentFlags().BoolVar(&logToStderr, "logtostderr", false,
		"Log to stderr instead of to files")
	cmd.PersistentFlags().BoolVar(&cmdutil.DisableInteractive, "non-interactive", false,
		"Disable interactive mode for all commands")
	cmd.PersistentFlags().StringVar(&tracingFlag, "tracing", "",
		"Emit tracing to the specified endpoint. Use the `file:` scheme to write tracing data to a local file")
	cmd.PersistentFlags().StringVar(&otelTracesFlag, "otel-traces", "",
		"Export OpenTelemetry traces to the specified endpoint. "+
			"Use file:// for local JSON files, grpc:// or https:// for remote collectors")
	cmd.PersistentFlags().StringVar(&otelMetricsFlag, "otel-metrics", "",
		"Export CLI and descendant RSS as OpenTelemetry metrics (file:// for OTLP JSONL, grpc:// or https:// for collectors)")
	cmd.PersistentFlags().StringVar(&profiling, "profiling", "",
		"Emit CPU and memory profiles and an execution trace to '[filename].[pid].{cpu,mem,trace}', respectively")
	cmd.PersistentFlags().IntVar(&memProfileRate, "memprofilerate", 0,
		"Enable more precise (and expensive) memory allocation profiles by setting runtime.MemProfileRate")
	cmd.PersistentFlags().IntVarP(&verbose, "verbose", "v", 0,
		"Enable verbose logging (e.g., v=3); anything >3 is very verbose")
	cmd.PersistentFlags().StringVar(
		&color, "color", "auto", "Colorize output. Choices are: always, never, raw, auto")

	setCommandGroups(cmd, []commandGroup{
		// Common commands:
		{
			Name: "Stack Management Commands",
			Commands: []*cobra.Command{
				newcmd.NewNewCmd(hm),
				config.NewConfigCmd(pkgWorkspace.Instance),
				cmdStack.NewStackCmd(),
				console.NewConsoleCmd(pkgWorkspace.Instance),
				operations.NewImportCmd(hm),
				operations.NewRefreshCmd(hm),
				state.NewStateCmd(),
				install.NewInstallCmd(pkgWorkspace.Instance),
			},
		},
		{
			Name: "Deployment Commands",
			Commands: []*cobra.Command{
				operations.NewUpCmd(hm),
				operations.NewDestroyCmd(hm),
				operations.NewPreviewCmd(hm),
				cancel.NewCancelCmd(pkgWorkspace.Instance),
			},
		},
		{
			Name: "Environment Commands",
			Commands: []*cobra.Command{
				cmdEnv.NewEnvCmd(helpers),
			},
		},
		{
			Name: "Pulumi Cloud Commands",
			Commands: []*cobra.Command{
				auth.NewLoginCmd(pkgWorkspace.Instance, cmdBackend.DefaultLoginManager, env.Global()),
				auth.NewLogoutCmd(pkgWorkspace.Instance),
				whoami.NewWhoAmICmd(pkgWorkspace.Instance, cmdBackend.DefaultLoginManager),
				org.NewOrgCmd(),
				project.NewProjectCmd(hm),
				deployment.NewDeploymentCmd(pkgWorkspace.Instance),
				delivery.NewDeliveryCmd(hm),
				cloud.NewAPICmd(),
				insights.NewInsightsCmd(),
				cmdDo.NewDoCmd(cmdBackend.DefaultLoginManager, pkgWorkspace.Instance,
					nil, nil, nil, cmdDo.DefaultRunStatefulUpdate),
			},
		},
		{
			Name: "Policy Management Commands",
			Commands: []*cobra.Command{
				policy.NewPolicyCmd(),
			},
		},
		{
			Name: "Plugin Commands",
			Commands: []*cobra.Command{
				plugin.NewPluginCmd(),
				schema.NewSchemaCmd(),
				packagecmd.NewPackageCmd(),
			},
		},
		{
			Name: "Other Commands",
			Commands: []*cobra.Command{
				cmdVersion.NewVersionCmd(),
				about.NewAboutCmd(pkgWorkspace.Instance),
				completion.NewGenCompletionCmd(cmd),
				notifications.NewNotificationsCmd(),
			},
		},

		// Less common, and thus hidden, commands:
		{
			Name: "Hidden Commands",
			Commands: []*cobra.Command{
				markdown.NewGenMarkdownCmd(cmd),
			},
		},

		// We have a set of commands that are still experimental
		//     hidden unless PULUMI_EXPERIMENTAL is set to true.
		{
			Name: "Experimental Commands",
			Commands: []*cobra.Command{
				convert.NewConvertCmd(cmdBackend.DefaultLoginManager, pkgWorkspace.Instance),
				logs.NewLogsCmd(pkgWorkspace.Instance),
				templatecmd.NewTemplateCmd(),
			},
		},
		// We have a set of options that are useful for developers of pulumi
		//    hidden unless PULUMI_DEBUG_COMMANDS is set to true.
		{
			Name: "Developer Commands",
			Commands: []*cobra.Command{
				trace.NewViewTraceCmd(),
				trace.NewConvertTraceCmd(),
				events.NewReplayEventsCmd(),
				events.NewEventsCmd(),
				clispec.NewGenCLISpecCmd(cmd),
			},
		},
		{
			Name: "AI Commands",
			Commands: []*cobra.Command{
				neo.NewNeoCmd(),
				agent.NewAgentCmd(),
				skill.NewSkillCmd(hm),
			},
		},
	})

	cmd.PersistentFlags().StringVar(&tracingHeaderFlag, "tracing-header", "",
		"Include the tracing header with the given contents.")

	if !env.DebugCommands.Value() {
		err := cmd.PersistentFlags().MarkHidden("tracing-header")
		contract.IgnoreError(err)
	}

	// Since we define a custom command for generating shell completions
	// (`gen-completion` / `newGenCompletionCmd`), we disable Cobra's default
	// completion command as a recommended best practice.
	cmd.CompletionOptions.DisableDefaultCmd = true

	// With all the commands registered, we can walk the tree to build the
	// environment variable declarations.
	declareFlagsAsEnvironmentVariables(cmd)

	// Patch commands so that invalid invocations exit non-zero with
	// suggestions for closely-matching commands.
	rattler.Install(cmd)

	return cmd, cleanup
}

// haveNewerDevVersion checks whether we have a newer dev version available.
func haveNewerDevVersion(devVersion semver.Version, curVersion semver.Version) bool {
	if devVersion.Major != curVersion.Major {
		return devVersion.Major > curVersion.Major
	}
	if devVersion.Minor != curVersion.Minor {
		return devVersion.Minor > curVersion.Minor
	}
	if devVersion.Patch != curVersion.Patch {
		return devVersion.Patch > curVersion.Patch
	}

	// The dev version string looks like: v1.0.0-11-g4ff08363.  We
	// can determine whether we have a newer dev version by
	// comparing the second part of the version string, which is
	// the number of commits since the last tag.
	devVersionParts := strings.Split(devVersion.String(), "-")
	curVersionParts := strings.Split(curVersion.String(), "-")

	// We're being leninent with parsing here.  If we can't parse
	// a version number correctly for any reason, we default to
	// pretending there is no newer version, and not warning the
	// user.  As this is only a warning this is better than
	// asserting or crashing in the error case.
	if len(devVersionParts) != 3 || len(curVersionParts) != 3 {
		return false
	}
	devCommits, err := strconv.Atoi(devVersionParts[1])
	if err != nil {
		return false
	}
	curCommits, err := strconv.Atoi(curVersionParts[1])
	if err != nil {
		return false
	}
	return devCommits > curCommits
}

// isJSONOutput reports whether cmd was asked to write JSON, through `--json` or `--output json`.
func isJSONOutput(cmd *cobra.Command) bool {
	if f := cmd.Flags().Lookup("json"); f != nil && f.Value.String() == "true" {
		return true
	}
	f := cmd.Flags().Lookup("output")
	return f != nil && f.Value.String() == "json"
}

type updateCheckResult struct {
	diag        *diag.Diag
	versionInfo cachedVersionInfo
}

// checkForUpdate checks to see if the CLI needs to be updated, and if so emits a warning, as well as information
// as to how it can be upgraded.
func checkForUpdate(ctx context.Context, cloudURL string, metadata map[string]string) *updateCheckResult {
	curVer, err := semver.ParseTolerant(version.Version)
	if err != nil {
		slog.InfoContext(ctx, "error parsing current version", "err", err)
	}

	// We don't care about warning about updates if this is a locally-compiled version
	if isLocalVersion(curVer) {
		return nil
	}

	isCurVerDev := isDevVersion(curVer)
	canPrompt, lastPromptTimestampMS := checkVersionPrompt(isCurVerDev)

	latestVer, oldestAllowedVer, devVer, err := getCLIVersionInfo(ctx, cloudURL, metadata)
	if err != nil {
		slog.InfoContext(ctx, fmt.Sprintf("error fetching latest version information; set %s to true to skip update checks",
			env.SkipUpdateCheck.Var().Name()), "err", err)
	}

	willPrompt := canPrompt &&
		((isCurVerDev && haveNewerDevVersion(devVer, curVer)) ||
			(!isCurVerDev && oldestAllowedVer.GT(curVer)))

	if willPrompt {
		lastPromptTimestampMS = time.Now().UnixMilli() // We're prompting, update the timestamp
	}

	if willPrompt {
		if isCurVerDev {
			latestVer = devVer
		}

		msg := getUpgradeMessage(latestVer, curVer, isCurVerDev)
		return &updateCheckResult{
			diag: diag.RawMessage("", msg),
			versionInfo: cachedVersionInfo{
				LatestVersion:         latestVer.String(),
				OldestWithoutWarning:  oldestAllowedVer.String(),
				LatestDevVersion:      devVer.String(),
				LastPromptTimeStampMS: lastPromptTimestampMS,
			},
		}
	}

	return nil
}

// getCLIMetadata returns a map of metadata about the given CLI command.
func getCLIMetadata(cmd *cobra.Command, environ []string, args []string) map[string]string {
	if cmd == nil {
		return nil
	}

	command := cmd.CommandPath()

	flags := strings.Join(changedFlagNames(cmd), " ")

	if command == "pulumi plugin run" {
		if len(args) > 0 {
			positionals := positionalArgs(cmd, args)
			if len(positionals) > 0 {
				command += " " + positionals[0]
			}
		}
	}

	if command == "pulumi do" {
		positionals := positionalArgs(cmd, args)
		// Include the resource/function token
		if len(positionals) > 0 {
			command += " " + positionals[0]
		}
		if len(positionals) > 1 {
			switch positionals[1] {
			case "create", "read", "patch", "delete", "list":
				command += " " + positionals[1]
			}
		}
	}

	env := []string{}
	for _, e := range environ {
		parts := strings.Split(e, "=")
		if len(parts) == 2 && strings.HasPrefix(parts[0], "PULUMI_") {
			env = append(env, parts[0])
		}
	}
	envString := strings.Join(env, " ")

	metadata := map[string]string{
		"Command":     command,
		"Flags":       flags,
		"Environment": envString,
	}

	return metadata
}

func changedFlagNames(cmd *cobra.Command) []string {
	var flags []string
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Changed {
			flags = append(flags, "--"+f.Name)
		}
	})
	return flags
}

// positionalArgs extracts positional arguments from a raw argument list,
// filtering out flags. This is used for commands with DisableFlagParsing
// where args contains everything including flags. Known flags from the
// command are registered so pflag can skip over their values correctly;
// unknown flags are also tolerated.
func positionalArgs(cmd *cobra.Command, args []string) []string {
	fs := pflag.NewFlagSet("telemetry", pflag.ContinueOnError)
	fs.ParseErrorsAllowlist.UnknownFlags = true
	// Register the command's own flags so pflag can correctly skip their
	// values (e.g. --package "foo" should not treat "foo" as positional).
	// Visit both Flags() and PersistentFlags() to cover all defined flags;
	// cobra merges them during Execute(), but we may run before that merge.
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		fs.AddFlag(f)
	})
	cmd.PersistentFlags().VisitAll(func(f *pflag.Flag) {
		if fs.Lookup(f.Name) == nil {
			fs.AddFlag(f)
		}
	})
	// Silence any output from parsing errors.
	fs.SetOutput(io.Discard)
	_ = fs.Parse(args)
	return fs.Args()
}

// getCLIVersionInfo returns information about the latest version of the CLI and the oldest version that should be
// allowed without warning, as well as the amount of time to cache this information.
func getCLIVersionInfo(
	ctx context.Context,
	cloudURL string,
	metadata map[string]string,
) (semver.Version, semver.Version, semver.Version, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	creds, err := workspace.GetStoredCredentials()
	var account workspace.Account
	if err != nil || creds.Current != cloudURL {
		metadata = nil
	} else if stored, err := workspace.GetAccount(cloudURL); err == nil {
		account = stored
	}

	client := client.NewClient(cloudURL, account.AccessToken, false, cmdutil.Diag()).
		WithRefresh(account.RefreshToken, func(accessToken string, expiresAt time.Time, refreshToken string) error {
			account.SetCredentials(accessToken, expiresAt, refreshToken)
			return account.Save(cloudURL, false)
		})
	latest, oldest, dev, err := client.GetCLIVersionInfo(ctx, metadata)
	if err != nil {
		return semver.Version{}, semver.Version{}, semver.Version{}, err
	}

	brewLatest, isBrew, err := getLatestBrewFormulaVersion()
	if err != nil {
		slog.InfoContext(ctx, "error determining if the running executable was installed with brew", "err", err)
	}
	if isBrew {
		// When consulting Homebrew for version info, we just use the latest version as the oldest allowed.
		latest, oldest, dev = brewLatest, brewLatest, brewLatest
	}

	// Don't return the err from getLatestBrewFormulaVersion here, we just log that above.
	return latest, oldest, dev, nil
}

// cacheVersionInfo saves version information in a cache file to be looked up later.
func cacheVersionInfo(info cachedVersionInfo) error {
	updateCheckFile, err := pkgWorkspace.GetCachedVersionFilePath()
	if err != nil {
		return err
	}

	file, err := os.OpenFile(updateCheckFile, os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer contract.IgnoreClose(file)

	return json.NewEncoder(file).Encode(info)
}

// readVersionInfo reads version information from the cache file.
func readVersionInfo() (cachedVersionInfo, error) {
	updateCheckFile, err := pkgWorkspace.GetCachedVersionFilePath()
	if err != nil {
		return cachedVersionInfo{}, err
	}

	file, err := os.Open(updateCheckFile)
	if err != nil {
		return cachedVersionInfo{}, err
	}
	defer contract.IgnoreClose(file)

	var info cachedVersionInfo
	if err := json.NewDecoder(file).Decode(&info); err != nil {
		return cachedVersionInfo{}, err
	}

	return info, nil
}

// checkVersionPrompt determines if
//   - enough time has passed since we last prompted the user
//   - the timestamp when we last prompted the user
//
// If we can't read the cached versions file, we return true and a zero time,
// indicating that we want to possibly prompt the user for an upgrade.
func checkVersionPrompt(devVersion bool) (bool, int64) {
	updateCheckFile, err := pkgWorkspace.GetCachedVersionFilePath()
	if err != nil {
		return true, 0
	}

	ts, err := times.Stat(updateCheckFile)
	if err != nil {
		return true, 0
	}

	info, err := readVersionInfo()
	if err != nil {
		return true, 0
	}

	// Prompt at most once a day for regular versions, and at most once an hour for dev versions.
	promptCacheTime := 24 * time.Hour
	if devVersion {
		promptCacheTime = 1 * time.Hour
	}

	// Fallback to the file modification date if we didn't save a last prompt timestamp yet.
	lastPrompt := ts.ModTime()
	if info.LastPromptTimeStampMS > 0 {
		lastPrompt = time.UnixMilli(info.LastPromptTimeStampMS)
	}

	nextPrompt := lastPrompt.Add(promptCacheTime)
	expired := nextPrompt.Before(time.Now())

	return expired, lastPrompt.UnixMilli()
}

// cachedVersionInfo is the on disk format of the version information the CLI caches between runs.
type cachedVersionInfo struct {
	LatestVersion         string `json:"latestVersion"`
	OldestWithoutWarning  string `json:"oldestWithoutWarning"`
	LatestDevVersion      string `json:"latestDevVersion"`
	LastPromptTimeStampMS int64  `json:"LastPromptMS,omitempty"`
}

// getUpgradeMessage gets a message to display to a user instructing them they are out of date and how to move from
// current to latest.
func getUpgradeMessage(latest semver.Version, current semver.Version, isDevVersion bool) string {
	cmd := getUpgradeCommand(isDevVersion)

	// If the current version is "very old", we'll return a more urgent message. "Very old" is defined as more than 24
	// minor versions behind when the major versions are the same. Assuming a release cadence of on average 1 minor
	// version per week, this translates to roughly 6 months. Note that we don't consider major version differences, since
	// it's hard to know what we'd want to do in those cases. E.g. it might be that a new version of Pulumi is radically
	// different, rather than "just improved", and so we don't want to warn about that.
	prefix := "A new version of Pulumi is available."

	minorDiff := diffMinorVersions(current, latest)
	if minorDiff > 24 {
		prefix = colors.SpecAttention +
			"You are running a very old version of Pulumi and should upgrade as soon as possible." + colors.Reset
	}

	msg := fmt.Sprintf("%s To upgrade from version '%s' to '%s', ", prefix, current, latest)
	if cmd != "" {
		msg += "run \n   " + cmd + "\nor "
	}

	msg += "visit https://pulumi.com/docs/install/ for manual instructions and release notes."
	return msg
}

// diffMinorVersions compares two semver versions.
//   - If the major versions of the two versions are the same, it returns the difference in their minor versions. This
//     difference will be a positive number if v2 is greater than v1 and a negative number if v1 is greater than v2.
//   - If the major versions differ, it returns 0.
func diffMinorVersions(v1 semver.Version, v2 semver.Version) int64 {
	if v1.Major != v2.Major {
		return 0
	}

	return int64(v2.Minor - v1.Minor)
}

// getUpgradeCommand returns a command that will upgrade the CLI to the newest version. If we can not determine how
// the CLI was installed, the empty string is returned.
func getUpgradeCommand(isDevVersion bool) string {
	curUser, err := user.Current()
	if err != nil {
		return ""
	}

	exe, err := os.Executable()
	if err != nil {
		return ""
	}

	isBrew, err := isBrewInstall(exe)
	if err != nil {
		slog.Info("error determining if the running executable was installed with brew", "err", err)
	}
	if isBrew {
		return "$ brew update && brew upgrade pulumi"
	}

	if filepath.Dir(exe) != filepath.Join(curUser.HomeDir, workspace.BookkeepingDir, "bin") {
		return ""
	}

	if runtime.GOOS != "windows" {
		command := "$ curl -sSL https://get.pulumi.com | sh"
		if isDevVersion {
			command = command + " -s -- --version dev"
		}
		return command
	}

	powershellCmd := `"%SystemRoot%\System32\WindowsPowerShell\v1.0\powershell.exe"`

	if _, err := exec.LookPath("powershell"); err == nil {
		powershellCmd = "powershell"
	}

	powershellCmd = "> " + powershellCmd + ` -NoProfile -InputFormat None -ExecutionPolicy Bypass -Command "iex ` +
		`((New-Object System.Net.WebClient).DownloadString('https://get.pulumi.com/install.ps1'))"`
	if isDevVersion {
		powershellCmd = powershellCmd + " -version dev"
	}
	return powershellCmd
}

// isBrewInstall returns true if the current running executable is running on macOS and was installed with brew.
func isBrewInstall(exe string) (bool, error) {
	if runtime.GOOS != "darwin" {
		return false, nil
	}

	exePath, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return false, err
	}

	brewBin, err := exec.LookPath("brew")
	if err != nil {
		return false, err
	}

	brewPrefixCmd := exec.Command(brewBin, "--prefix", "pulumi")
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	brewPrefixCmd.Stdout = &stdout
	brewPrefixCmd.Stderr = &stderr
	if err = brewPrefixCmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			ee.Stderr = stderr.Bytes()
		}
		return false, fmt.Errorf("'brew --prefix pulumi' failed: %w", err)
	}

	brewPrefixCmdOutput := strings.TrimSpace(stdout.String())
	if brewPrefixCmdOutput == "" {
		return false, errors.New("trimmed output from 'brew --prefix pulumi' is empty")
	}

	brewPrefixPath, err := filepath.EvalSymlinks(brewPrefixCmdOutput)
	if err != nil {
		return false, err
	}

	brewPrefixExePath := filepath.Join(brewPrefixPath, "bin", "pulumi")
	return exePath == brewPrefixExePath, nil
}

func getLatestBrewFormulaVersion() (semver.Version, bool, error) {
	exe, err := os.Executable()
	if err != nil {
		return semver.Version{}, false, err
	}

	isBrew, err := isBrewInstall(exe)
	if err != nil {
		return semver.Version{}, false, err
	}
	if !isBrew {
		return semver.Version{}, false, nil
	}

	const formulaJSON = "https://formulae.brew.sh/api/formula/pulumi.json"
	url, err := url.Parse(formulaJSON)
	contract.AssertNoErrorf(err, "Could not parse URL %q", formulaJSON)

	resp, err := httputil.DoWithRetry(&http.Request{
		Method: http.MethodGet,
		URL:    url,
	}, http.DefaultClient)
	if err != nil {
		return semver.Version{}, false, err
	}
	defer contract.IgnoreClose(resp.Body)

	type versions struct {
		Stable string `json:"stable"`
	}
	var formula struct {
		Versions versions `json:"versions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&formula); err != nil {
		return semver.Version{}, false, err
	}

	stable, err := semver.ParseTolerant(formula.Versions.Stable)
	if err != nil {
		return semver.Version{}, false, err
	}
	return stable, true, nil
}

func isLocalVersion(s semver.Version) bool {
	if len(s.Pre) == 0 {
		return false
	}

	devStrings := regexp.MustCompile(`alpha|beta|dev|rc`)
	return !s.Pre[0].IsNum && devStrings.MatchString(s.Pre[0].VersionStr)
}

func isDevVersion(s semver.Version) bool {
	if len(s.Pre) == 0 {
		return false
	}

	devRegex := regexp.MustCompile(`\d*-g[0-9a-f]*$`)
	return !s.Pre[0].IsNum && devRegex.MatchString(s.Pre[0].VersionStr)
}

// We want to expose all the flags on all the commands as configurable with
// environment variables. To do this, we walk the Cobra command tree, and
// declare an environment variable for each flag. Because the Cobra arguments
// have some basic type information, we can use it to do things like accepting 1
// and 0 as boolean values.
func declareFlagsAsEnvironmentVariables(cmd *cobra.Command) {
	convertToEnvironmentVariable := func(name string) string {
		name = strings.ReplaceAll(name, "-", "_")
		name = "OPTION_" + strings.ToUpper(name)

		return name
	}

	exposeAsEnvironmentVariable := func(f *pflag.Flag) {
		name := convertToEnvironmentVariable(f.Name)

		var env declared.Value
		switch f.Value.Type() {
		case "int", "int32":
			env = declared.Int(name, f.Usage)
		case "bool":
			env = declared.Bool(name, f.Usage)
		default:
			env = declared.String(name, f.Usage)
		}

		value, present := env.Underlying()
		if f.Changed || !present {
			return
		}

		switch f.Value.Type() {
		case "bool":
			switch strings.ToLower(value) {
			case "true", "1":
				_ = f.Value.Set("true")
			case "false", "0":
				_ = f.Value.Set("false")
			}
		case "stringArray", "stringSlice":
			csv, err := parseArrayAsCSV(value)
			if err != nil {
				csv = []string{value}
			}

			for _, v := range csv {
				_ = f.Value.Set(v)
			}
		case "string", "int", "int32", "int64", "duration", "Delimiter":
			_ = f.Value.Set(value)
		default:
			// Hello! If you're reading this, you've found a new CLI type and we don't
			// know how to express it as an environment variable. Please add a case
			// above to handle it.
			panic("unexpected CLI type: " + f.Value.Type())
		}

		f.Changed = true
	}

	cmd.PersistentFlags().VisitAll(exposeAsEnvironmentVariable)
	cmd.Flags().VisitAll(exposeAsEnvironmentVariable)

	for _, command := range cmd.Commands() {
		declareFlagsAsEnvironmentVariables(command)
	}
}

func parseArrayAsCSV(val string) ([]string, error) {
	if val == "" {
		return []string{}, nil
	}
	stringReader := strings.NewReader(val)
	csvReader := csv.NewReader(stringReader)
	return csvReader.Read()
}
