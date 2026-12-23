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

// A stand-in for the Pulumi CLI that records its commands.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func main() {
	args := strings.Join(os.Args[1:], " ")
	if err := record(args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if fail := os.Getenv("STUB_FAIL"); fail != "" && regexp.MustCompile(fail).MatchString(args) {
		fmt.Fprintln(os.Stderr, os.Getenv("STUB_ERROR"))
		os.Exit(1)
	}
}

func record(args string) error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	log, err := os.OpenFile(os.Getenv("STUB_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	_, err = fmt.Fprintf(log, "%s|%s|%s\n", filepath.Base(dir), os.Getenv("PULUMI_BACKEND_URL"), args)
	return err
}
