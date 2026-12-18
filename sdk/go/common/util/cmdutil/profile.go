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
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"runtime/pprof"
	"runtime/trace"
	"slices"
	"sync"
	"time"

	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"go.opentelemetry.io/otel/attribute"
)

func InitProfiling(prefix string, memProfileRate int) error {
	cpu, err := os.Create(fmt.Sprintf("%s.%v.cpu", prefix, os.Getpid()))
	if err != nil {
		return fmt.Errorf("could not start CPU profile: %w", err)
	}
	if err = pprof.StartCPUProfile(cpu); err != nil {
		return fmt.Errorf("could not start CPU profile: %w", err)
	}

	exec, err := os.Create(fmt.Sprintf("%s.%v.trace", prefix, os.Getpid()))
	if err != nil {
		return fmt.Errorf("could not start execution trace: %w", err)
	}
	if err = trace.Start(exec); err != nil {
		return fmt.Errorf("could not start execution trace: %w", err)
	}

	if memProfileRate > 0 {
		runtime.MemProfileRate = memProfileRate
		go memoryProfileWriteLoop(prefix)
	}

	return nil
}

func CloseProfiling(prefix string) error {
	pprof.StopCPUProfile()
	trace.Stop()

	// get up-to-date statistics
	return writeMemoryProfile(prefix)
}

func writeMemoryProfile(prefix string) error {
	mem, err := os.Create(fmt.Sprintf("%s.%v.mem", prefix, os.Getpid()))
	if err != nil {
		return fmt.Errorf("could not create memory profile: %w", err)
	}
	defer contract.IgnoreClose(mem)

	runtime.GC()
	if err = pprof.Lookup("allocs").WriteTo(mem, 0); err != nil {
		return fmt.Errorf("could not write memory profile: %w", err)
	}
	return nil
}

type RSSProcess struct {
	PID   int
	Start uint64
	Name  string
	Bytes int64
}

type RSSSample struct {
	Self            RSSProcess
	Descendants     []RSSProcess
	DescendantBytes int64
	Complete        bool
}

func CurrentProcessStartID() (uint64, error) {
	return currentProcessStartID()
}

func MeasureRSS(ctx context.Context) (RSSSample, error) {
	if err := ctx.Err(); err != nil {
		return RSSSample{}, err
	}
	sample, err := readRSS(ctx)
	if err != nil {
		return RSSSample{}, err
	}
	if err := ctx.Err(); err != nil {
		return RSSSample{}, err
	}
	sample.sumDescendants()
	return sample, nil
}

func collectDescendantRSS(
	ctx context.Context, root int, children func(int) ([]int, bool), read func(int, int) (RSSProcess, error),
) ([]RSSProcess, bool) {
	seen := map[int]bool{root: true}
	queue := []int{root}
	var result []RSSProcess
	complete := true
	for len(queue) > 0 {
		if ctx.Err() != nil {
			return result, false
		}
		parent := queue[0]
		queue = queue[1:]
		pids, ok := children(parent)
		complete = complete && ok
		for _, pid := range pids {
			if ctx.Err() != nil {
				return result, false
			}
			if pid <= 0 || seen[pid] {
				continue
			}
			seen[pid] = true
			queue = append(queue, pid)
			process, err := read(pid, parent)
			if err != nil {
				complete = false
				continue
			}
			result = append(result, process)
		}
	}
	return result, complete
}

func (s *RSSSample) sumDescendants() {
	s.DescendantBytes = 0
	for _, process := range s.Descendants {
		s.DescendantBytes += process.Bytes
	}
}

type MetricsReporter interface {
	GaugeInt64(name, unit string, value int64, attrs ...attribute.KeyValue)
	LocalGaugeInt64(name, unit string, value int64, attrs ...attribute.KeyValue)
}

type sampledGauge struct {
	name      string
	unit      string
	value     int64
	attrs     attribute.Set
	localOnly bool
}

type metricSample struct {
	at     time.Time
	gauges []sampledGauge
}

func (s *metricSample) GaugeInt64(name, unit string, value int64, attrs ...attribute.KeyValue) {
	s.gauges = append(s.gauges, sampledGauge{
		name: name, unit: unit, value: value, attrs: attribute.NewSet(slices.Clone(attrs)...),
	})
}

func (s *metricSample) LocalGaugeInt64(name, unit string, value int64, attrs ...attribute.KeyValue) {
	s.GaugeInt64(name, unit, value, attrs...)
	s.gauges[len(s.gauges)-1].localOnly = true
}

type metricSampler = func(context.Context, MetricsReporter) error

var (
	samplerMu sync.Mutex
	samplers  = map[time.Duration][]metricSampler{}
)

func RegisterSampler(interval time.Duration, sample func(context.Context, MetricsReporter) error) {
	contract.Requiref(interval > 0, "interval", "must be positive")
	contract.Requiref(sample != nil, "sample", "must not be nil")
	samplerMu.Lock()
	defer samplerMu.Unlock()
	samplers[interval] = append(samplers[interval], sample)
}

func StartSamplers(ctx context.Context, executionTrace bool, traceAttrs ...attribute.KeyValue) func() error {
	otelMu.RLock()
	metrics := otelMetrics
	otelMu.RUnlock()
	executionTrace = executionTrace && trace.IsEnabled()
	if metrics == nil && !executionTrace {
		return nil
	}

	samplerMu.Lock()
	groups := make(map[time.Duration][]metricSampler, len(samplers))
	for interval, callbacks := range samplers {
		groups[interval] = slices.Clone(callbacks)
	}
	samplerMu.Unlock()

	traceResource := attribute.NewSet(slices.Clone(traceAttrs)...)
	return startSamplers(ctx, groups, func(ctx context.Context, sample metricSample) {
		if executionTrace {
			traceMetricSample(ctx, traceResource, sample)
		}
		if metrics != nil {
			metrics.submit(sample)
		}
	})
}

func startSamplers(
	ctx context.Context, groups map[time.Duration][]metricSampler, report func(context.Context, metricSample),
) func() error {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	results := make(chan error, len(groups))
	for interval, callbacks := range groups {
		sample := func() error {
			var firstErr error
			at := time.Now()
			for _, callback := range callbacks {
				if ctx.Err() != nil {
					break
				}
				point := metricSample{at: at}
				if err := callback(ctx, &point); err != nil {
					if firstErr == nil && !errors.Is(err, ctx.Err()) {
						firstErr = err
					}
					continue
				}
				if len(point.gauges) != 0 {
					report(ctx, point)
				}
			}
			return firstErr
		}
		firstErr := sample()
		wg.Go(func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					results <- firstErr
					return
				case <-ticker.C:
					if err := sample(); firstErr == nil {
						firstErr = err
					}
				}
			}
		})
	}
	return sync.OnceValue(func() error {
		cancel()
		wg.Wait()
		close(results)
		var err error
		for result := range results {
			err = errors.Join(err, result)
		}
		return err
	})
}

func traceMetricSample(ctx context.Context, resource attribute.Set, sample metricSample) {
	for _, gauge := range sample.gauges {
		attrs := make(map[string]any, resource.Len()+gauge.attrs.Len())
		for _, set := range []attribute.Set{resource, gauge.attrs} {
			it := set.Iter()
			for it.Next() {
				kv := it.Attribute()
				attrs[string(kv.Key)] = kv.Value.AsInterface()
			}
		}
		data, err := json.Marshal(struct {
			Time       time.Time      `json:"time"`
			Value      int64          `json:"value"`
			Unit       string         `json:"unit"`
			Attributes map[string]any `json:"attributes,omitempty"`
		}{sample.at, gauge.value, gauge.unit, attrs})
		if err == nil {
			trace.Log(ctx, gauge.name, string(data))
		}
	}
}

func memoryProfileWriteLoop(prefix string) {
	// Every 5 seconds write a memory profile (in case we crash before we get a chance)
	for i := 0; ; i++ {
		time.Sleep(5 * time.Second)

		mem, err := os.Create(fmt.Sprintf("%s.%v.mem.%d", prefix, os.Getpid(), i))
		if err != nil {
			contract.IgnoreClose(mem)
			fmt.Fprintf(os.Stderr, "could not create memory profile: %s\n", err.Error())

			return
		}

		runtime.GC() // get up-to-date statistics
		if err = pprof.Lookup("allocs").WriteTo(mem, 0); err != nil {
			fmt.Fprintf(os.Stderr, "could not create memory profile: %s\n", err.Error())
		}

		contract.IgnoreClose(mem)
		os.Remove(fmt.Sprintf("%s.%v.mem.%d", prefix, os.Getpid(), i-1))
	}
}
