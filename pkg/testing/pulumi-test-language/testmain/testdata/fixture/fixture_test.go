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

package fixture

import (
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pulumi/pulumi/pkg/v3/testing/pulumi-test-language/testmain"
)

func TestMain(m *testing.M) {
	if os.Getenv("TESTMAIN_NIL_LANGUAGE") != "" {
		testmain.Register(m, nil)
		return
	}
	testmain.Register(m, &language{})
	if os.Getenv("TESTMAIN_REGISTER_AFTER_RUN") != "" {
		testmain.Register(m, &language{})
	}
}

type language struct {
	setupCalls atomic.Int64
	closeCalls atomic.Int64
	active     atomic.Int64
}

func (l *language) Setup() error {
	fmt.Println("suite setup")
	if l.setupCalls.Add(1) != 1 {
		return errors.New("setup called more than once")
	}
	if os.Getenv("TESTMAIN_SETUP_FAIL") != "" {
		return errors.New("intentional setup failure")
	}
	return nil
}

func (l *language) Run(t *testing.T, name string) {
	t.Parallel()
	if l.setupCalls.Load() != 1 || l.closeCalls.Load() != 0 {
		t.Error("Run called outside the setup/close lifetime")
	}
	if t.Name() != name {
		t.Errorf("name changed: %q != %q", t.Name(), name)
	}
	l.active.Add(1)
	t.Cleanup(func() {
		t.Log("case cleanup")
		l.active.Add(-1)
	})
	if name == os.Getenv("TESTMAIN_SKIP") {
		t.Skip("intentional skip")
	}
	t.Log("language case:", name)
	if name == os.Getenv("TESTMAIN_SLEEP") {
		time.Sleep(time.Second)
	}
	if name == os.Getenv("TESTMAIN_FAIL") {
		t.Error("intentional language failure")
	}
	if answer() != 42 {
		t.Error("unexpected answer")
	}
}

func (l *language) Close() error {
	fmt.Println("suite cleanup")
	if l.closeCalls.Add(1) != 1 || l.setupCalls.Load() != 1 || l.active.Load() != 0 {
		return errors.New("invalid setup/close lifetime")
	}
	if os.Getenv("TESTMAIN_CLOSE_FAIL") != "" {
		return errors.New("intentional close failure")
	}
	return nil
}

func TestNormal(t *testing.T) {
	t.Parallel()
	t.Log("ordinary test")
	if os.Getenv("TESTMAIN_FAIL") == "TestNormal" {
		t.Error("intentional ordinary failure")
	}
	if answer() != 42 {
		t.Error("unexpected answer")
	}
}

func BenchmarkNormal(b *testing.B) {
	for b.Loop() {
		answer()
	}
}

func FuzzNormal(f *testing.F) {
	f.Add("seed")
	f.Fuzz(func(t *testing.T, input string) {
		if input == "" {
			t.Skip("empty input")
		}
	})
}

func Example() {
	fmt.Println(answer())
	// Output: 42
}
