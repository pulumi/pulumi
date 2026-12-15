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
	"errors"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var getProcessMemoryInfo = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

type windowsRSSInfo struct {
	size       uint32
	_          uint32
	_          uintptr
	workingSet uintptr
	_          [6]uintptr
}

const rssSupported = true

func windowsRSS(process windows.Handle) (windowsRSSInfo, error) {
	var info windowsRSSInfo
	info.size = uint32(unsafe.Sizeof(info))
	ok, _, err := getProcessMemoryInfo.Call(uintptr(process), uintptr(unsafe.Pointer(&info)), uintptr(info.size))
	if ok == 0 {
		return info, err
	}
	return info, nil
}

func readRSS() (rssSample, error) {
	names := make(map[int]string)
	read := func(pid, _ int) (rssProcess, error) {
		handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
		if err != nil {
			return rssProcess{}, err
		}
		defer windows.CloseHandle(handle)
		info, err := windowsRSS(handle)
		if err != nil {
			return rssProcess{}, err
		}
		var created, exited, kernel, user windows.Filetime
		if err := windows.GetProcessTimes(handle, &created, &exited, &kernel, &user); err != nil {
			return rssProcess{}, err
		}
		if exited.HighDateTime != 0 || exited.LowDateTime != 0 {
			return rssProcess{}, os.ErrProcessDone
		}
		return rssProcess{
			PID: pid, Start: uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime),
			Name: names[pid], Bytes: int64(info.workingSet),
		}, nil
	}
	pid := os.Getpid()
	self, err := read(pid, 0)
	if err != nil {
		return rssSample{}, err
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return rssSample{Self: self}, nil
	}
	defer windows.CloseHandle(snapshot)
	byParent := make(map[int][]int)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		parent := int(entry.ParentProcessID)
		child := int(entry.ProcessID)
		byParent[parent] = append(byParent[parent], child)
		names[child] = windows.UTF16ToString(entry.ExeFile[:])
	}
	self.Name = names[pid]
	descendants, complete := collectDescendantRSS(pid, func(parent int) ([]int, bool) {
		return byParent[parent], true
	}, read)
	return rssSample{Self: self, Descendants: descendants, Complete: complete && errors.Is(err, windows.ERROR_NO_MORE_FILES)}, nil
}
