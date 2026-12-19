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

package cmdutil

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/pmetric/pmetricotlp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/resource"
)

func TestRSSDescendantTotal(t *testing.T) {
	t.Parallel()

	children := map[int][]int{1: {2, 3}, 2: {4}}
	for _, test := range []struct {
		processes map[int]int64
		total     int64
		complete  bool
	}{
		{map[int]int64{1: 500, 2: 300, 3: 50, 4: 50}, 400, true},
		{map[int]int64{1: 500, 2: 100, 3: 300, 4: 50}, 450, true},
		{map[int]int64{1: 500, 2: 200, 4: 300}, 500, false},
	} {
		descendants, complete := collectDescendantRSS(t.Context(), 1, func(parent int) ([]int, bool) {
			return children[parent], true
		}, func(pid, _ int) (RSSProcess, error) {
			bytes, ok := test.processes[pid]
			if !ok {
				return RSSProcess{}, os.ErrNotExist
			}
			return RSSProcess{PID: pid, Bytes: bytes}, nil
		})
		sample := RSSSample{Descendants: descendants, Complete: complete}
		sample.sumDescendants()
		require.Equal(t, test.total, sample.DescendantBytes)
		require.Equal(t, test.complete, sample.Complete)
	}
}

func TestRSSNative(t *testing.T) {
	t.Parallel()

	if !rssSupported {
		t.Skip("RSS profiling is not supported")
	}
	executable, err := os.Executable()
	require.NoError(t, err)
	cmd := exec.CommandContext(context.WithoutCancel(t.Context()), executable, "-test.run=^TestRSSHelperProcess$")
	cmd.Env = append(os.Environ(), "PULUMI_TEST_RSS_HELPER=1")
	in, err := cmd.StdinPipe()
	require.NoError(t, err)
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		require.NoError(t, in.Close())
		require.NoError(t, cmd.Wait())
	})
	var ready [1]byte
	_, err = io.ReadFull(out, ready[:])
	require.NoError(t, err)
	require.Equal(t, byte('r'), ready[0])

	sample, err := MeasureRSS(t.Context())
	require.NoError(t, err)
	require.Equal(t, os.Getpid(), sample.Self.PID)
	start, err := CurrentProcessStartID()
	require.NoError(t, err)
	require.Equal(t, sample.Self.Start, start)
	require.Positive(t, sample.Self.Bytes)
	index := slices.IndexFunc(sample.Descendants, func(child RSSProcess) bool {
		return child.PID == cmd.Process.Pid
	})
	require.NotEqual(t, -1, index)
	require.Positive(t, sample.Descendants[index].Bytes)
}

func TestRSSHelperProcess(t *testing.T) {
	t.Parallel()

	if os.Getenv("PULUMI_TEST_RSS_HELPER") != "1" {
		return
	}
	_, err := os.Stdout.Write([]byte{'r'})
	require.NoError(t, err)
	_, err = io.Copy(io.Discard, os.Stdin)
	require.NoError(t, err)
}

func TestSamplersShareTickAndStop(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	var samples []metricSample
	first := true
	groups := map[time.Duration][]metricSampler{
		10 * time.Millisecond: {
			func(ctx context.Context, sink MetricsReporter) error {
				if first {
					first = false
					sink.GaugeInt64("first", "1", 1)
					return nil
				}
				close(started)
				<-ctx.Done()
				return ctx.Err()
			},
			func(_ context.Context, sink MetricsReporter) error {
				sink.GaugeInt64("second", "1", 2)
				return nil
			},
		},
	}
	stop := startSamplers(t.Context(), groups, func(_ context.Context, sample metricSample) {
		samples = append(samples, sample)
	})
	t.Cleanup(func() { require.NoError(t, stop()) })
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		require.FailNow(t, "second sampling tick did not start")
	}
	require.NoError(t, stop())
	require.Len(t, samples, 2)
	require.Equal(t, samples[0].at, samples[1].at)
	require.Equal(t, "first", samples[0].gauges[0].name)
	require.Equal(t, "second", samples[1].gauges[0].name)
}

const rssTestInvocationID = "80930293-eebe-498f-a3cc-769846c7a353"

func testMetricSample(at time.Time, value int64) metricSample {
	sample := metricSample{at: at}
	sample.GaugeInt64("pulumi.test.gauge", "By", value)
	sample.LocalGaugeInt64("pulumi.test.local", "By", value+1, attribute.String("label", "local"))
	return sample
}

func TestSampledMetricsFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "rss.jsonl")
	urlPath := filepath.ToSlash(path)
	if runtime.GOOS == "windows" {
		urlPath = "/" + urlPath
	}
	endpoint := url.URL{Scheme: "file", Path: urlPath}
	require.NoError(t, InitOtelMetrics(t.Context(), endpoint.String(), rssTestInvocationID,
		attribute.Int("pulumi.cli.pid", 1234), attribute.String("pulumi.cli.start_id", "5678"),
	))
	t.Cleanup(func() { require.NoError(t, CloseOtelMetrics()) })
	require.True(t, IsOTelMetricsEnabled())
	otelMu.RLock()
	session := otelMetrics
	otelMu.RUnlock()

	start := time.Unix(123, 0)
	session.submit(testMetricSample(start, 20))
	session.submit(testMetricSample(start.Add(100*time.Millisecond), 35))
	require.NoError(t, CloseOtelMetrics())
	require.False(t, IsOTelMetricsEnabled())

	f, err := os.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, f.Close()) })
	reader := bufio.NewScanner(f)
	require.True(t, reader.Scan())
	data, err := (&pmetric.JSONUnmarshaler{}).UnmarshalMetrics(reader.Bytes())
	require.NoError(t, err)
	require.False(t, reader.Scan())
	require.NoError(t, reader.Err())

	checkMetricPoints(t, data, start, map[string][]int64{
		"pulumi.test.gauge": {20, 35},
		"pulumi.test.local": {21, 36},
	})
}

func TestSampledMetricsHTTP(t *testing.T) {
	t.Parallel()

	received := make(chan pmetric.Metrics, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/metrics" {
			http.NotFound(w, r)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		req := pmetricotlp.NewExportRequest()
		if err := req.UnmarshalProto(body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		select {
		case received <- req.Metrics():
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusConflict)
		}
	}))
	t.Cleanup(server.Close)

	exporter, err := newOtelMetricsExporter(t.Context(), server.URL)
	require.NoError(t, err)
	start := time.Unix(123, 0)
	input := make(chan metricSample, 2)
	input <- testMetricSample(start, 20)
	input <- testMetricSample(start.Add(100*time.Millisecond), 30)
	close(input)
	metricsResource := resource.NewSchemaless(
		attribute.String("pulumi.cli.invocation_id", rssTestInvocationID),
		attribute.Int("pulumi.cli.pid", 1234),
		attribute.String("pulumi.cli.start_id", "5678"),
	)
	require.NoError(t, errors.Join(exporter.run(t.Context(), input, metricsResource), exporter.close(t.Context())))
	require.Len(t, received, 1)
	checkMetricPoints(t, <-received, start, map[string][]int64{"pulumi.test.gauge": {20, 30}})
}

func checkMetricPoints(t *testing.T, data pmetric.Metrics, start time.Time, want map[string][]int64) {
	t.Helper()

	rm := data.ResourceMetrics().At(0)
	attrs := rm.Resource().Attributes().AsRaw()
	require.Equal(t, rssTestInvocationID, attrs["pulumi.cli.invocation_id"])
	require.Equal(t, int64(1234), attrs["pulumi.cli.pid"])
	require.Equal(t, "5678", attrs["pulumi.cli.start_id"])

	metrics := rm.ScopeMetrics().At(0).Metrics()
	require.Equal(t, len(want), metrics.Len())
	for i := range metrics.Len() {
		metric := metrics.At(i)
		require.Equal(t, "By", metric.Unit())
		points := metric.Gauge().DataPoints()
		expected := want[metric.Name()]
		require.NotEmpty(t, expected)
		require.Equal(t, len(expected), points.Len())
		for j, value := range expected {
			point := points.At(j)
			at := start.Add(time.Duration(j) * 100 * time.Millisecond)
			require.Equal(t, at.UnixNano(), point.Timestamp().AsTime().UnixNano())
			require.Equal(t, value, point.IntValue())
		}
		delete(want, metric.Name())
	}
}
