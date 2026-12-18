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
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
)

const rssSupported = true

func currentProcessStartID() (uint64, error) {
	pid := os.Getpid()
	process, _, err := readLinuxProcessStat(pid, strconv.Itoa(pid))
	return process.Start, err
}

func readLinuxProcessStat(pid int, name string) (RSSProcess, int, error) {
	data, err := os.ReadFile("/proc/" + name + "/stat")
	if err != nil {
		return RSSProcess{}, -1, err
	}
	record := string(data)
	open, close := strings.IndexByte(record, '('), strings.LastIndexByte(record, ')')
	if open < 0 || close <= open {
		return RSSProcess{}, -1, fmt.Errorf("invalid process name for PID %d", pid)
	}
	fields := strings.Fields(record[close+1:])
	if len(fields) < 22 {
		return RSSProcess{}, -1, fmt.Errorf("incomplete process info for PID %d", pid)
	}
	parent, err := strconv.Atoi(fields[1])
	if err != nil {
		return RSSProcess{}, -1, err
	}
	start, startErr := strconv.ParseUint(fields[19], 10, 64)
	pages, rssErr := strconv.ParseInt(fields[21], 10, 64)
	if startErr != nil || rssErr != nil || pages < 0 {
		return RSSProcess{}, parent, fmt.Errorf("invalid RSS or start time for PID %d", pid)
	}
	return RSSProcess{
		PID: pid, Start: start,
		Name: strings.ToValidUTF8(record[open+1:close], "�"), Bytes: pages * int64(os.Getpagesize()),
	}, parent, nil
}

func readRSS(ctx context.Context) (RSSSample, error) {
	dirs, err := os.ReadDir("/proc")
	if err != nil {
		return RSSSample{}, err
	}
	stats := make(map[int]RSSProcess)
	byParent := make(map[int][]int)
	for _, dir := range dirs {
		if err := ctx.Err(); err != nil {
			return RSSSample{}, err
		}
		pid, err := strconv.Atoi(dir.Name())
		if err != nil || pid <= 0 {
			continue
		}
		process, parent, err := readLinuxProcessStat(pid, dir.Name())
		if parent >= 0 {
			byParent[parent] = append(byParent[parent], pid)
		}
		if err == nil {
			stats[pid] = process
		}
	}
	read := func(pid, _ int) (RSSProcess, error) {
		process, ok := stats[pid]
		if !ok {
			return RSSProcess{}, fmt.Errorf("cannot read RSS for process %d", pid)
		}
		return process, nil
	}
	pid := os.Getpid()
	self, err := read(pid, 0)
	if err != nil {
		return RSSSample{}, err
	}
	descendants, complete := collectDescendantRSS(ctx, pid, func(parent int) ([]int, bool) {
		return byParent[parent], true
	}, read)
	return RSSSample{Self: self, Descendants: descendants, Complete: complete}, nil
}
