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

package cmdutil

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	opentracing "github.com/opentracing/opentracing-go"
	"github.com/pulumi/appdash"
	appdash_opentracing "github.com/pulumi/appdash/opentracing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/fsutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/otelreceiver"
	otellog "github.com/pulumi/pulumi/sdk/v3/go/common/util/otelreceiver/logging"
	jaeger "github.com/uber/jaeger-client-go"
	"github.com/uber/jaeger-client-go/transport/zipkin"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/instrumentation"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// TracingEndpoint is the Zipkin-compatible tracing endpoint where tracing data will be sent.
var TracingEndpoint string

// TracingToFile indicates if pulumi was called with a file:// scheme URL (--tracing=file:///...).
//
// Deprecated: Even in this case TracingEndpoint will now have the tcp:// scheme and will point to a
// proxy server that will append traces to the user-specified file. Plugins should respect
// TracingEndpoint and ignore TracingToFile.
var TracingToFile bool

var TracingRootSpan opentracing.Span

var traceCloser io.Closer

// otelMu protects otelEndpoint, otelReceiver, and otelTracerProvider from concurrent access.
var otelMu sync.RWMutex

// otelEndpoint is the OTLP gRPC endpoint where plugins should send OpenTelemetry telemetry.
var otelEndpoint string

// logReceiverEndpoint is the OTLP gRPC endpoint for log collection.
var logReceiverEndpoint string

var (
	otelReceiver       *otelreceiver.Receiver
	otelTracerProvider *sdktrace.TracerProvider
	appdashBridge      *otelreceiver.AppDashBridge
)

type localStore struct {
	path  string
	store *appdash.MemoryStore
}

func (s *localStore) Close() error {
	f, err := os.Create(s.path)
	if err != nil {
		return err
	}
	defer contract.IgnoreClose(f)
	return s.store.Write(f)
}

func IsTracingEnabled() bool {
	return TracingEndpoint != ""
}

// InitTracing initializes tracing
func InitTracing(name, rootSpanName, tracingEndpoint string) {
	// If no tracing endpoint was provided, just return. The default global tracer is already a no-op tracer.
	if tracingEndpoint == "" {
		return
	}

	endpointURL, err := url.Parse(tracingEndpoint)
	if err != nil {
		log.Fatalf("invalid tracing endpoint: %v", err)
	}

	var tracer opentracing.Tracer
	switch endpointURL.Scheme {
	case "file":
		// If the endpoint is a file:// URL, use a local tracer.
		TracingToFile = true

		path := endpointURL.Path
		if path == "" {
			path = endpointURL.Opaque
		}
		if path == "" {
			log.Fatalf("invalid tracing endpoint: %v", err)
		}

		store := &localStore{
			path:  path,
			store: appdash.NewMemoryStore(),
		}
		traceCloser = store

		collector := appdash.NewLocalCollector(store.store)
		tracer = appdash_opentracing.NewTracer(collector)

		proxyEndpoint, err := startProxyAppDashServer(collector)
		if err != nil {
			log.Fatal(err)
		}

		// Instead of storing the original endpoint, store the
		// proxy endpoint. The TracingEndpoint global var is
		// consumed by code forking off sub-processes, and we
		// want those sending data to the proxy endpoint, so
		// it cleanly lands in the file managed by the parent
		// process.
		TracingEndpoint = proxyEndpoint

	case "tcp":
		// Store the tracing endpoint
		TracingEndpoint = tracingEndpoint

		// If the endpoint scheme is tcp, use an Appdash endpoint.
		collector := appdash.NewRemoteCollector(endpointURL.Host)
		traceCloser = collector
		tracer = appdash_opentracing.NewTracer(collector)

	default:
		// Store the tracing endpoint
		TracingEndpoint = tracingEndpoint

		// Jaeger tracer can be initialized with a transport that will
		// report tracing Spans to a Zipkin backend
		transport, err := zipkin.NewHTTPTransport(
			tracingEndpoint,
			zipkin.HTTPBatchSize(1),
			zipkin.HTTPLogger(jaeger.StdLogger),
		)
		if err != nil {
			log.Fatalf("Cannot initialize HTTP transport: %v", err)
		}

		// create Jaeger tracer
		t, closer := jaeger.NewTracer(
			name,
			jaeger.NewConstSampler(true), // sample all traces
			jaeger.NewRemoteReporter(transport))

		tracer, traceCloser = t, closer
	}

	// Set the ambient tracer
	opentracing.SetGlobalTracer(tracer)

	// If a root span was requested, start it now.
	if rootSpanName != "" {
		var options []opentracing.StartSpanOption
		for _, tag := range rootSpanTags() {
			options = append(options, tag)
		}
		TracingRootSpan = tracer.StartSpan(rootSpanName, options...)
		go collectMemStats(rootSpanName)
	}
}

// CloseTracing ensures that all pending spans have been flushed.  It should be called before process exit.
func CloseTracing() {
	if !IsTracingEnabled() {
		return
	}

	if TracingRootSpan != nil {
		TracingRootSpan.Finish()
	}

	if traceCloser != nil {
		contract.IgnoreClose(traceCloser)
	}
}

// IsOTelEnabled returns true if OTEL is enabled via environment variable or endpoint is set.
func IsOTelEnabled() bool {
	otelMu.RLock()
	defer otelMu.RUnlock()
	return otelEndpoint != ""
}

// OTelEndpoint returns the OTLP gRPC endpoint where plugins should send OpenTelemetry telemetry.
func OTelEndpoint() string {
	otelMu.RLock()
	defer otelMu.RUnlock()
	return otelEndpoint
}

// LogReceiverEndpoint returns the OTLP gRPC endpoint for log collection.
func LogReceiverEndpoint() string {
	otelMu.RLock()
	defer otelMu.RUnlock()
	return logReceiverEndpoint
}

// InitOtelReceiver starts the OTLP receiver with the given endpoint and
// optional log exporter.  The given server options are applied to the
// receiver's gRPC server.
func InitOtelReceiver(endpoint string, logExporter otellog.LogExporter, opts ...grpc.ServerOption) error {
	if endpoint == "" && logExporter == nil {
		return nil
	}

	var spanExporter otelreceiver.SpanExporter
	if endpoint != "" {
		var err error
		spanExporter, err = otelreceiver.NewExporter(endpoint)
		if err != nil {
			return fmt.Errorf("failed to create OTLP exporter: %w", err)
		}
	}

	receiver, err := otelreceiver.Start(spanExporter, logExporter, opts...)
	if err != nil {
		if spanExporter != nil {
			_ = spanExporter.Shutdown(context.Background())
		}
		return fmt.Errorf("failed to start OTLP receiver: %w", err)
	}

	ep := receiver.Endpoint()

	otelMu.Lock()
	otelReceiver = receiver
	logReceiverEndpoint = ep
	if spanExporter != nil {
		otelEndpoint = ep
	}
	otelMu.Unlock()

	if spanExporter != nil {
		// Start the AppDash bridge so that legacy OpenTracing plugins can send
		// spans that get converted to OTLP and forwarded to the same exporter.
		bridge, err := otelreceiver.StartAppDashBridge(spanExporter)
		if err != nil {
			_ = receiver.Shutdown(context.Background())
			_ = spanExporter.Shutdown(context.Background())
			return fmt.Errorf("failed to start AppDash bridge: %w", err)
		}

		otelMu.Lock()
		appdashBridge = bridge
		otelMu.Unlock()

		// Set TracingEndpoint to the AppDash bridge so legacy plugins
		// (providers that only speak OpenTracing) send their spans through
		// it.  We intentionally do NOT call InitTracing() here: the CLI
		// uses OTel for its own spans and does not need an OpenTracing
		// tracer.  Keeping the global tracer as a no-op avoids duplicate
		// spans on the engine's gRPC server interceptors while still
		// letting provider plugins connect via --tracing.  Root provider
		// spans are grafted onto the OTel trace via SetTraceParent().
		TracingEndpoint = bridge.Endpoint()

		logging.V(5).Infof("Started local OTLP receiver at %s with exporter for %s", ep, endpoint)
		logging.V(5).Infof("Started AppDash bridge at %s for legacy OpenTracing plugins", bridge.Endpoint())

		// Set up Otel TracerProvider for CLI's own spans
		if err := InitOtelTracing("pulumi-cli", ep); err != nil {
			logging.V(3).Infof("failed to initialize OTel tracer provider: %v", err)
		}
	} else {
		logging.V(5).Infof("Started local OTLP receiver at %s (logs only)", ep)
	}

	return nil
}

func runTokenHeaders() map[string]string {
	token := env.RPCToken.Value()
	if token == "" {
		return nil
	}
	return map[string]string{"authorization": "Bearer " + token}
}

// InitOTelTracing initializes OTel tracing for a service connecting to the given OTLP endpoint.
func InitOtelTracing(serviceName, endpoint string) error {
	if endpoint == "" {
		return nil
	}
	ctx := context.Background()

	conn, err := grpc.NewClient(endpoint,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return fmt.Errorf("failed to create gRPC connection: %w", err)
	}

	traceExporter, err := otlptracegrpc.New(ctx,
		otlptracegrpc.WithGRPCConn(conn),
		otlptracegrpc.WithHeaders(runTokenHeaders()),
	)
	if err != nil {
		return fmt.Errorf("failed to create trace exporter: %w", err)
	}

	res, err := resource.Merge(
		resource.Environment(),
		resource.NewWithAttributes("", semconv.ServiceName(serviceName)),
	)
	contract.AssertNoErrorf(err, "resource.Merge should never fail")

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(traceExporter),
		sdktrace.WithResource(res),
	)

	otelMu.Lock()
	otelTracerProvider = tp
	otelMu.Unlock()

	otel.SetTracerProvider(tp)

	// Set up W3C Trace Context propagator for context propagation across process boundaries
	otel.SetTextMapPropagator(propagation.TraceContext{})

	return nil
}

type otelMetricsSession struct {
	input   chan metricSample
	done    chan error
	cancel  context.CancelFunc
	dropped int
}

var otelMetrics *otelMetricsSession

func InitOtelMetrics(ctx context.Context, endpoint, invocationID string, attrs ...attribute.KeyValue) error {
	if endpoint == "" {
		return nil
	}
	otelMu.Lock()
	defer otelMu.Unlock()
	if otelMetrics != nil {
		return errors.New("OpenTelemetry metrics are already initialized")
	}
	exporter, err := newOtelMetricsExporter(ctx, endpoint)
	if err != nil {
		return err
	}
	exportCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	session := &otelMetricsSession{
		input: make(chan metricSample, 256), done: make(chan error, 1), cancel: cancel,
	}
	otelMetrics = session
	resourceAttrs := make([]attribute.KeyValue, 0, len(attrs)+3)
	resourceAttrs = append(resourceAttrs, attrs...)
	resourceAttrs = append(resourceAttrs,
		attribute.String("service.name", "pulumi-cli"),
		attribute.String("os.type", runtime.GOOS),
		attribute.String("pulumi.cli.invocation_id", invocationID),
	)
	metricsResource := resource.NewSchemaless(resourceAttrs...)
	go func() {
		session.done <- errors.Join(exporter.run(exportCtx, session.input, metricsResource), exporter.close(exportCtx))
	}()
	return nil
}

func IsOTelMetricsEnabled() bool {
	otelMu.RLock()
	defer otelMu.RUnlock()
	return otelMetrics != nil
}

func CloseOtelMetrics() error {
	otelMu.Lock()
	session := otelMetrics
	otelMetrics = nil
	otelMu.Unlock()
	if session == nil {
		return nil
	}
	close(session.input)
	timer := time.AfterFunc(5*time.Second, session.cancel)
	defer timer.Stop()
	defer session.cancel()
	err := <-session.done
	if session.dropped != 0 {
		err = errors.Join(err, fmt.Errorf("dropped %d metric samples", session.dropped))
	}
	return err
}

func (s *otelMetricsSession) submit(sample metricSample) {
	otelMu.Lock()
	defer otelMu.Unlock()
	if otelMetrics != s {
		return
	}
	select {
	case s.input <- sample:
	default:
		s.dropped++
	}
}

type otelMetricsExporter struct {
	export       func(context.Context, *metricdata.ResourceMetrics) error
	close        func(context.Context) error
	includeLocal bool
}

func newOtelMetricsExporter(ctx context.Context, endpoint string) (*otelMetricsExporter, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, errors.New("invalid metrics endpoint URL")
	}
	switch u.Scheme {
	case "file":
		if u.Path == "" || (u.Host != "" && u.Host != "localhost") {
			return nil, errors.New("metrics file endpoint requires a local path")
		}
		f, err := os.Create(filepath.FromSlash(fsutil.NormalizeFileURLPath(u.Path)))
		if err != nil {
			return nil, err
		}
		return &otelMetricsExporter{
			includeLocal: true,
			close:        func(context.Context) error { return f.Close() },
			export: func(_ context.Context, data *metricdata.ResourceMetrics) error {
				encoded, err := marshalMetricsJSON(data)
				if err != nil {
					return err
				}
				_, err = f.Write(append(encoded, '\n'))
				return err
			},
		}, nil
	case "grpc", "grpcs":
		if u.Host == "" {
			return nil, errors.New("metrics gRPC endpoint requires a host")
		}
		scheme := "https"
		if u.Scheme == "grpc" {
			scheme = "http"
		}
		target := url.URL{Scheme: scheme, Host: u.Host}
		exporter, err := otlpmetricgrpc.New(ctx, otlpmetricgrpc.WithEndpointURL(target.String()))
		if err != nil {
			return nil, err
		}
		return &otelMetricsExporter{export: exporter.Export, close: exporter.Shutdown}, nil
	case "http", "https":
		if u.Host == "" {
			return nil, errors.New("metrics HTTP endpoint requires a host")
		}
		if u.Path == "" || u.Path == "/" {
			u.Path = "/v1/metrics"
		}
		exporter, err := otlpmetrichttp.New(ctx, otlpmetrichttp.WithEndpointURL(u.String()))
		if err != nil {
			return nil, err
		}
		return &otelMetricsExporter{export: exporter.Export, close: exporter.Shutdown}, nil
	default:
		return nil, fmt.Errorf("unsupported metrics endpoint scheme: %q", u.Scheme)
	}
}

func encodeSampledMetrics(
	samples []metricSample, metricsResource *resource.Resource, includeLocal bool,
) *metricdata.ResourceMetrics {
	type gaugeKey struct{ name, unit string }
	gauges := map[gaugeKey][]metricdata.DataPoint[int64]{}
	for _, sample := range samples {
		for _, gauge := range sample.gauges {
			if gauge.localOnly && !includeLocal {
				continue
			}
			id := gaugeKey{gauge.name, gauge.unit}
			gauges[id] = append(gauges[id], metricdata.DataPoint[int64]{
				Time: sample.at, Value: gauge.value, Attributes: gauge.attrs,
			})
		}
	}
	if len(gauges) == 0 {
		return nil
	}
	scope := metricdata.ScopeMetrics{
		Scope:   instrumentation.Scope{Name: "pulumi.cli"},
		Metrics: make([]metricdata.Metrics, 0, len(gauges)),
	}
	for key, points := range gauges {
		scope.Metrics = append(scope.Metrics, metricdata.Metrics{
			Name: key.name, Unit: key.unit, Data: metricdata.Gauge[int64]{DataPoints: points},
		})
	}
	return &metricdata.ResourceMetrics{Resource: metricsResource, ScopeMetrics: []metricdata.ScopeMetrics{scope}}
}

func marshalMetricsJSON(data *metricdata.ResourceMetrics) ([]byte, error) {
	out := pmetric.NewMetrics()
	rm := out.ResourceMetrics().AppendEmpty()
	putAttributes := func(dst pcommon.Map, attrs []attribute.KeyValue) error {
		for _, attr := range attrs {
			if err := dst.PutEmpty(string(attr.Key)).FromRaw(attr.Value.AsInterface()); err != nil {
				return err
			}
		}
		return nil
	}
	if err := putAttributes(rm.Resource().Attributes(), data.Resource.Attributes()); err != nil {
		return nil, err
	}
	for _, scope := range data.ScopeMetrics {
		sm := rm.ScopeMetrics().AppendEmpty()
		sm.Scope().SetName(scope.Scope.Name)
		for _, metric := range scope.Metrics {
			gauge, ok := metric.Data.(metricdata.Gauge[int64])
			if !ok {
				return nil, fmt.Errorf("unsupported metric type in JSON export: %T", metric.Data)
			}
			m := sm.Metrics().AppendEmpty()
			m.SetName(metric.Name)
			m.SetUnit(metric.Unit)
			points := m.SetEmptyGauge().DataPoints()
			for _, point := range gauge.DataPoints {
				dp := points.AppendEmpty()
				dp.SetTimestamp(pcommon.NewTimestampFromTime(point.Time))
				dp.SetIntValue(point.Value)
				if err := putAttributes(dp.Attributes(), point.Attributes.ToSlice()); err != nil {
					return nil, err
				}
			}
		}
	}
	return (&pmetric.JSONMarshaler{}).MarshalMetrics(out)
}

func (e *otelMetricsExporter) run(
	ctx context.Context, input <-chan metricSample, metricsResource *resource.Resource,
) error {
	const batchSize = 10
	batch := make([]metricSample, 0, batchSize)
	var firstErr error
	flush := func() {
		if len(batch) == 0 {
			return
		}
		data := encodeSampledMetrics(batch, metricsResource, e.includeLocal)
		batch = batch[:0]
		if data == nil {
			return
		}
		exportCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if err := e.export(exportCtx, data); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	for sample := range input {
		batch = append(batch, sample)
		if len(batch) == batchSize {
			flush()
		}
	}
	flush()
	return firstErr
}

// SetAppDashTraceParent tells the AppDash bridge to remap all incoming
// AppDash trace IDs to the given OTel trace ID, and to parent root AppDash
// spans under the given OTel span ID.  This grafts legacy OpenTracing spans
// onto the CLI's native OTel trace.
func SetAppDashTraceParent(traceID [16]byte, spanID [8]byte) {
	otelMu.RLock()
	b := appdashBridge
	otelMu.RUnlock()

	if b != nil {
		b.SetTraceParent(traceID, spanID)
	}
}

func CloseOtelTracing() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	otelMu.Lock()
	tp := otelTracerProvider
	otelTracerProvider = nil
	recv := otelReceiver
	otelReceiver = nil
	bridge := appdashBridge
	appdashBridge = nil
	otelEndpoint = ""
	logReceiverEndpoint = ""
	otelMu.Unlock()

	if tp != nil {
		if err := tp.Shutdown(ctx); err != nil {
			logging.V(3).Infof("error closing OTel tracer provider: %v", err)
		}
	}

	if bridge != nil {
		if err := bridge.Shutdown(ctx); err != nil {
			logging.V(3).Infof("error closing AppDash bridge: %v", err)
		}
	}

	if recv != nil {
		if err := recv.Shutdown(ctx); err != nil {
			logging.V(3).Infof("error closing OTLP receiver: %v", err)
		}
	}
}

// StartSpan starts a new OTel span with a stack trace attribute.
// This is a convenience wrapper around tracer.Start that automatically
// captures the call stack.
func StartSpan(
	ctx context.Context,
	tracer trace.Tracer,
	name string,
	opts ...trace.SpanStartOption,
) (context.Context, trace.Span) {
	// Capture stack trace, skipping this function and the runtime
	const maxDepth = 32
	var pcs [maxDepth]uintptr
	n := runtime.Callers(2, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])

	var stackBuilder strings.Builder
	more := true
	for more {
		var frame runtime.Frame
		frame, more = frames.Next()
		fmt.Fprintf(&stackBuilder, "%s\n\t%s:%d\n", frame.Function, frame.File, frame.Line)
	}

	opts = append(opts, trace.WithAttributes(attribute.String("code.stacktrace", stackBuilder.String())))
	return tracer.Start(ctx, name, opts...)
}

type processStartTimeKey struct{}

// ContextWithProcessStartTime returns a new context with the given process start time.
func ContextWithProcessStartTime(ctx context.Context, t time.Time) context.Context {
	return context.WithValue(ctx, processStartTimeKey{}, t)
}

// ProcessStartTimeFromContext retrieves the process start time from the context.
func ProcessStartTimeFromContext(ctx context.Context) (time.Time, bool) {
	t, ok := ctx.Value(processStartTimeKey{}).(time.Time)
	return t, ok
}

func SetStringSpanAttributes(ctx context.Context, attrs map[string]string) {
	span := trace.SpanFromContext(ctx)
	if !span.SpanContext().IsValid() {
		return
	}
	for k, v := range attrs {
		span.SetAttributes(attribute.String(k, v))
	}
}

// Starts an AppDash server listening on any available TCP port
// locally and sends the spans and annotations to the given collector.
// Returns a Pulumi-formatted tracing endpoint pointing to this
// server.
//
// See https://github.com/sourcegraph/appdash/blob/master/cmd/appdash/example_app.go
func startProxyAppDashServer(collector appdash.Collector) (string, error) {
	l, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		return "", err
	}
	collectorPort := l.Addr().(*net.TCPAddr).Port

	cs := appdash.NewServer(l, collector)
	cs.Debug = true
	cs.Trace = true
	go cs.Start()

	// The default sends to stderr, which is unfortunate for
	// end-users. Discard for now.
	cs.Log = log.New(io.Discard, "appdash", 0)

	return fmt.Sprintf("tcp://127.0.0.1:%d", collectorPort), nil
}

// Computes initial tags to write to the `TracingRootSpan`, which can
// be useful for aggregating trace data in benchmarks.
func rootSpanTags() []opentracing.Tag {
	tags := []opentracing.Tag{
		{
			Key:   "os.Args",
			Value: os.Args,
		},
		{
			Key:   "runtime.GOOS",
			Value: runtime.GOOS,
		},
		{
			Key:   "runtime.GOARCH",
			Value: runtime.GOARCH,
		},
		{
			Key:   "runtime.GOMAXPROCS",
			Value: runtime.GOMAXPROCS(0),
		},
		{
			Key:   "runtime.NumCPU",
			Value: runtime.NumCPU(),
		},
	}

	// Promote all env vars `pulumi_tracing_tag_foo=bar` into tags `foo: bar`.
	envPrefix := "pulumi_tracing_tag_"
	for _, e := range os.Environ() {
		pair := strings.SplitN(e, "=", 2)
		envVarName := strings.ToLower(pair[0])
		envVarValue := pair[1]

		if after, ok := strings.CutPrefix(envVarName, envPrefix); ok {
			tags = append(tags, opentracing.Tag{
				Key:   after,
				Value: envVarValue,
			})
		}
	}

	return tags
}

// Samples memory stats in the background at 1s intervals, and creates
// spans for the data. This is currently opt-in via
// `PULUMI_TRACING_MEMSTATS_POLL_INTERVAL=1s` or similar. Consider
// collecting this by default later whenever tracing is enabled as we
// calibrate that the overhead is low enough.
func collectMemStats(spanPrefix string) {
	memStats := runtime.MemStats{}
	maxStats := runtime.MemStats{}

	poll := func() {
		if TracingRootSpan == nil {
			return
		}

		runtime.ReadMemStats(&memStats)

		// report cumulative metrics as is
		TracingRootSpan.SetTag("runtime.NumCgoCall", runtime.NumCgoCall())
		TracingRootSpan.SetTag("MemStats.TotalAlloc", memStats.TotalAlloc)
		TracingRootSpan.SetTag("MemStats.Mallocs", memStats.Mallocs)
		TracingRootSpan.SetTag("MemStats.Frees", memStats.Frees)
		TracingRootSpan.SetTag("MemStats.PauseTotalNs", memStats.PauseTotalNs)
		TracingRootSpan.SetTag("MemStats.NumGC", memStats.NumGC)

		// for other metrics report the max

		if memStats.Sys > maxStats.Sys {
			maxStats.Sys = memStats.Sys
			TracingRootSpan.SetTag("MemStats.Sys.Max", maxStats.Sys)
		}

		if memStats.HeapAlloc > maxStats.HeapAlloc {
			maxStats.HeapAlloc = memStats.HeapAlloc
			TracingRootSpan.SetTag("MemStats.HeapAlloc.Max", maxStats.HeapAlloc)
		}

		if memStats.HeapSys > maxStats.HeapSys {
			maxStats.HeapSys = memStats.HeapSys
			TracingRootSpan.SetTag("MemStats.HeapSys.Max", maxStats.HeapSys)
		}

		if memStats.HeapIdle > maxStats.HeapIdle {
			maxStats.HeapIdle = memStats.HeapIdle
			TracingRootSpan.SetTag("MemStats.HeapIdle.Max", maxStats.HeapIdle)
		}

		if memStats.HeapInuse > maxStats.HeapInuse {
			maxStats.HeapInuse = memStats.HeapInuse
			TracingRootSpan.SetTag("MemStats.HeapInuse.Max", maxStats.HeapInuse)
		}

		if memStats.HeapReleased > maxStats.HeapReleased {
			maxStats.HeapReleased = memStats.HeapReleased
			TracingRootSpan.SetTag("MemStats.HeapReleased.Max", maxStats.HeapReleased)
		}

		if memStats.HeapObjects > maxStats.HeapObjects {
			maxStats.HeapObjects = memStats.HeapObjects
			TracingRootSpan.SetTag("MemStats.HeapObjects.Max", maxStats.HeapObjects)
		}

		if memStats.StackInuse > maxStats.StackInuse {
			maxStats.StackInuse = memStats.StackInuse
			TracingRootSpan.SetTag("MemStats.StackInuse.Max", maxStats.StackInuse)
		}

		if memStats.StackSys > maxStats.StackSys {
			maxStats.StackSys = memStats.StackSys
			TracingRootSpan.SetTag("MemStats.StackSys.Max", maxStats.StackSys)
		}
	}

	interval := os.Getenv("PULUMI_TRACING_MEMSTATS_POLL_INTERVAL")

	if interval != "" {
		intervalDuration, err := time.ParseDuration(interval)
		if err == nil {
			for {
				poll()
				time.Sleep(intervalDuration)
			}
		}
	}
}
