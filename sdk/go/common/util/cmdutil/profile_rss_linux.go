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
	"fmt"
	"os"
	"strconv"
	"strings"
)

const rssSupported = true

func readRSS() (rssSample, error) {
	dirs, err := os.ReadDir("/proc")
	if err != nil {
		return rssSample{}, err
	}
	stats := make(map[int]rssProcess)
	pageSize := int64(os.Getpagesize())
	byParent := make(map[int][]int)
	for _, dir := range dirs {
		pid, err := strconv.Atoi(dir.Name())
		if err != nil || pid <= 0 {
			continue
		}
		data, err := os.ReadFile("/proc/" + dir.Name() + "/stat")
		if err != nil {
			continue
		}
		record := string(data)
		open, close := strings.IndexByte(record, '('), strings.LastIndexByte(record, ')')
		if open < 0 || close <= open {
			continue
		}
		fields := strings.Fields(record[close+1:])
		if len(fields) < 22 {
			continue
		}
		parent, parentErr := strconv.Atoi(fields[1])
		start, startErr := strconv.ParseUint(fields[19], 10, 64)
		pages, rssErr := strconv.ParseInt(fields[21], 10, 64)
		if parentErr != nil {
			continue
		}
		byParent[parent] = append(byParent[parent], pid)
		if startErr == nil && rssErr == nil && pages >= 0 {
			stats[pid] = rssProcess{
				PID: pid, Start: start, Name: strings.ToValidUTF8(record[open+1:close], "�"), Bytes: pages * pageSize,
			}
		}
	}
	read := func(pid, _ int) (rssProcess, error) {
		process, ok := stats[pid]
		if !ok {
			return rssProcess{}, fmt.Errorf("cannot read RSS for process %d", pid)
		}
		return process, nil
	}
	pid := os.Getpid()
	self, err := read(pid, 0)
	if err != nil {
		return rssSample{}, err
	}
	descendants, complete := collectDescendantRSS(pid, func(parent int) ([]int, bool) {
		return byParent[parent], true
	}, read)
	return rssSample{Self: self, Descendants: descendants, Complete: complete}, nil
}
