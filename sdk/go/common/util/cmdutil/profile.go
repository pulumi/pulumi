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
	"sync"
	"time"

	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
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

type rssProcess struct {
	PID   int    `json:"pid"`
	Start uint64 `json:"start,omitempty"`
	Name  string `json:"name,omitempty"`
	Bytes int64  `json:"bytes"`
}

type rssSample struct {
	Time        time.Time    `json:"time"`
	Self        rssProcess   `json:"self"`
	Descendants []rssProcess `json:"-"`
	Total       int64        `json:"descendantBytes"`
	Complete    bool         `json:"complete"`
}

func collectDescendantRSS(
	root int, children func(int) ([]int, bool), read func(int, int) (rssProcess, error),
) ([]rssProcess, bool) {
	seen := map[int]bool{root: true}
	queue := []int{root}
	var result []rssProcess
	complete := true
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		pids, ok := children(parent)
		complete = complete && ok
		for _, pid := range pids {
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

func (s *rssSample) sumDescendants() {
	s.Total = 0
	for _, process := range s.Descendants {
		s.Total += process.Bytes
	}
}

func InitRSSProfiling(ctx context.Context, endpoint string, executionTrace bool) (func() error, error) {
	executionTrace = executionTrace && trace.IsEnabled()
	if endpoint == "" && !executionTrace {
		return nil, nil
	}
	if !rssSupported {
		return nil, errors.ErrUnsupported
	}
	var exporter *rssMetricsExporter
	if endpoint != "" {
		var err error
		exporter, err = newRSSMetricsExporter(ctx, endpoint)
		if err != nil {
			return nil, err
		}
	}

	var metrics chan rssSample
	var result chan error
	var cancel context.CancelFunc
	if exporter != nil {
		metrics = make(chan rssSample, 256)
		result = make(chan error, 1)
		var exportCtx context.Context
		exportCtx, cancel = context.WithCancel(context.WithoutCancel(ctx))
		go func() {
			result <- errors.Join(exporter.run(exportCtx, metrics), exporter.close(exportCtx))
		}()
	}

	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		var sampleErr error
		dropped := 0
		logTrace := func(category string, value any) {
			if executionTrace {
				data, err := json.Marshal(value)
				if err == nil {
					trace.Log(ctx, category, string(data))
				}
			}
		}
		sample := func() {
			at := time.Now()
			s, err := readRSS()
			if err != nil {
				if sampleErr == nil {
					sampleErr = err
				}
				return
			}
			s.Time = at
			s.sumDescendants()
			if executionTrace {
				logTrace("pulumi.rss.sample", s)
				for _, process := range s.Descendants {
					logTrace("pulumi.rss.descendant", struct {
						Time time.Time `json:"time"`
						rssProcess
					}{s.Time, process})
				}
			}
			if metrics != nil {
				select {
				case metrics <- s:
				default:
					dropped++
				}
			}
		}
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		sample()
		for {
			select {
			case <-ticker.C:
				sample()
			case <-stop:
				sample()
				if metrics != nil {
					close(metrics)
				}
				if dropped != 0 {
					sampleErr = errors.Join(sampleErr, fmt.Errorf("dropped %d RSS metrics samples", dropped))
				}
				done <- sampleErr
				return
			}
		}
	}()

	return sync.OnceValue(func() error {
		close(stop)
		err := <-done
		if result == nil {
			return err
		}
		timer := time.AfterFunc(5*time.Second, cancel)
		defer timer.Stop()
		defer cancel()
		return errors.Join(err, <-result)
	}), nil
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
