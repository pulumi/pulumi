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
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

type darwinRSSInfo struct {
	_         [4]uint32
	parent    uint32
	_         [7]uint32
	comm      [16]byte
	name      [32]byte
	_         [6]uint32
	startSec  uint64
	startUsec uint64
	_         uint64
	resident  uint64
	_         [4]uint64
	_         [12]int32
}

var darwinRSSLibproc = sync.OnceValues(func() (darwinRSSAPI, error) {
	var api darwinRSSAPI
	lib, err := purego.Dlopen("/usr/lib/libproc.dylib", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		return api, err
	}
	children, err := purego.Dlsym(lib, "proc_listchildpids")
	if err != nil {
		return api, err
	}
	info, err := purego.Dlsym(lib, "proc_pidinfo")
	if err != nil {
		return api, err
	}
	purego.RegisterFunc(&api.children, children)
	purego.RegisterFunc(&api.info, info)
	return api, nil
})

type darwinRSSAPI struct {
	children func(int32, *int32, int32) int32
	info     func(int32, int32, uint64, *darwinRSSInfo, int32) int32
}

const rssSupported = true

func (api darwinRSSAPI) taskInfo(pid, parent int) (darwinRSSInfo, error) {
	const procPIDTaskAllInfo = 2
	var info darwinRSSInfo
	size := int32(unsafe.Sizeof(info))
	if api.info(int32(pid), procPIDTaskAllInfo, 0, &info, size) != size ||
		(parent != 0 && int(info.parent) != parent) {
		return darwinRSSInfo{}, fmt.Errorf("cannot read process info for PID %d", pid)
	}
	return info, nil
}

func (info darwinRSSInfo) startID() uint64 {
	return info.startSec*1_000_000 + info.startUsec
}

func currentProcessStartID() (uint64, error) {
	api, err := darwinRSSLibproc()
	if err != nil {
		return 0, err
	}
	info, err := api.taskInfo(os.Getpid(), 0)
	return info.startID(), err
}

func readRSS(ctx context.Context) (RSSSample, error) {
	api, err := darwinRSSLibproc()
	if err != nil {
		return RSSSample{}, err
	}
	pid := os.Getpid()
	read := func(pid, parent int) (RSSProcess, error) {
		info, err := api.taskInfo(pid, parent)
		if err != nil {
			return RSSProcess{}, err
		}
		name, _, _ := bytes.Cut(info.name[:], []byte{0})
		if len(name) == 0 {
			name, _, _ = bytes.Cut(info.comm[:], []byte{0})
		}
		return RSSProcess{
			PID: pid, Start: info.startID(),
			Name: strings.ToValidUTF8(string(name), "�"), Bytes: int64(info.resident),
		}, nil
	}
	self, err := read(pid, 0)
	if err != nil {
		return RSSSample{}, err
	}
	children := func(parent int) ([]int, bool) {
		for size := 16; ; size *= 2 {
			if ctx.Err() != nil {
				return nil, false
			}
			buf := make([]int32, size)
			n := api.children(int32(parent), &buf[0], int32(len(buf)*4))
			if n < 0 || int(n) > len(buf) {
				return nil, false
			}
			if int(n) == len(buf) {
				continue
			}
			pids := make([]int, n)
			for i, child := range buf[:n] {
				pids[i] = int(child)
			}
			return pids, true
		}
	}
	descendants, complete := collectDescendantRSS(ctx, pid, children, read)
	return RSSSample{Self: self, Descendants: descendants, Complete: complete}, nil
}
