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
		descendants, complete := collectDescendantRSS(1, func(parent int) ([]int, bool) {
			return children[parent], true
		}, func(pid, _ int) (rssProcess, error) {
			bytes, ok := test.processes[pid]
			if !ok {
				return rssProcess{}, os.ErrNotExist
			}
			return rssProcess{PID: pid, Bytes: bytes}, nil
		})
		sample := rssSample{Descendants: descendants, Complete: complete}
		sample.sumDescendants()
		require.Equal(t, test.total, sample.Total)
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

	sample, err := readRSS()
	require.NoError(t, err)
	require.Equal(t, os.Getpid(), sample.Self.PID)
	require.Positive(t, sample.Self.Bytes)
	index := slices.IndexFunc(sample.Descendants, func(child rssProcess) bool {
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

func TestRSSMetricsFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "rss.jsonl")
	urlPath := filepath.ToSlash(path)
	if runtime.GOOS == "windows" {
		urlPath = "/" + urlPath
	}
	endpoint := url.URL{Scheme: "file", Path: urlPath}
	exporter, err := newRSSMetricsExporter(t.Context(), endpoint.String())
	require.NoError(t, err)

	start := time.Unix(123, 0)
	input := make(chan rssSample, 3)
	input <- rssSample{
		Time: start, Self: rssProcess{Bytes: 20}, Descendants: []rssProcess{{PID: 2, Bytes: 10}},
		Total: 10, Complete: true,
	}
	input <- rssSample{Time: start.Add(100 * time.Millisecond), Self: rssProcess{Bytes: 35}, Complete: true}
	input <- rssSample{Time: start.Add(200 * time.Millisecond), Self: rssProcess{Bytes: 40}}
	close(input)
	require.NoError(t, errors.Join(exporter.run(t.Context(), input), exporter.close(t.Context())))

	f, err := os.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, f.Close()) })
	reader := bufio.NewScanner(f)
	require.True(t, reader.Scan())
	data, err := (&pmetric.JSONUnmarshaler{}).UnmarshalMetrics(reader.Bytes())
	require.NoError(t, err)
	require.False(t, reader.Scan())
	require.NoError(t, reader.Err())

	checkRSSMetricPoints(t, data, start, map[string][]int64{
		"pulumi.cli.rss":             {20, 35, 40},
		"pulumi.cli.total.rss":       {30, 35},
		"pulumi.cli.descendants.rss": {10, 0},
		"pulumi.cli.descendant.rss":  {10},
	})
}

func TestRSSMetricsHTTP(t *testing.T) {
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

	exporter, err := newRSSMetricsExporter(t.Context(), server.URL)
	require.NoError(t, err)
	start := time.Unix(123, 0)
	input := make(chan rssSample, 2)
	input <- rssSample{Time: start, Self: rssProcess{Bytes: 20}, Total: 10, Complete: true}
	input <- rssSample{Time: start.Add(100 * time.Millisecond), Self: rssProcess{Bytes: 30}, Complete: true}
	close(input)
	require.NoError(t, errors.Join(exporter.run(t.Context(), input), exporter.close(t.Context())))
	require.Len(t, received, 1)
	checkRSSMetricPoints(t, <-received, start, map[string][]int64{
		"pulumi.cli.rss":             {20, 30},
		"pulumi.cli.total.rss":       {30, 30},
		"pulumi.cli.descendants.rss": {10, 0},
	})
}

func checkRSSMetricPoints(t *testing.T, data pmetric.Metrics, start time.Time, want map[string][]int64) {
	t.Helper()

	metrics := data.ResourceMetrics().At(0).ScopeMetrics().At(0).Metrics()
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
