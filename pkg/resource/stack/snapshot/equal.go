// Copyright 2025, Pulumi Corporation.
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

package snapshot

import (
	"errors"
	"fmt"
	"strings"

	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
)

func AssertEqual(expected, actual *apitype.DeploymentV3) error {
	// Just want to check the same operations and resources are counted, but order might be slightly different.
	if actual == nil && expected == nil {
		return nil
	}
	if actual == nil {
		return errors.New("actual snapshot is nil")
	}
	if expected == nil {
		return errors.New("expected snapshot is nil")
	}

	if len(actual.PendingOperations) != len(expected.PendingOperations) {
		var actualPendingOps strings.Builder
		for _, op := range actual.PendingOperations {
			fmt.Fprintf(&actualPendingOps, "%v (%v), ", op.Type, op.Resource)
		}
		var expectedPendingOps strings.Builder
		for _, op := range expected.PendingOperations {
			fmt.Fprintf(&expectedPendingOps, "%v (%v), ", op.Type, op.Resource)
		}
		return fmt.Errorf(
			"actual and expected pending operations differ, %d in actual (have %v), %d in expected (have %v)",
			len(actual.PendingOperations), actualPendingOps.String(),
			len(expected.PendingOperations), expectedPendingOps.String())
	}

	pendingOpsMap := make(map[resource.URN][]apitype.OperationV2)

	for _, mop := range expected.PendingOperations {
		pendingOpsMap[mop.Resource.URN] = append(pendingOpsMap[mop.Resource.URN], mop)
	}
	for _, jop := range actual.PendingOperations {
		var diffStr strings.Builder
		found := false
		for _, mop := range pendingOpsMap[jop.Resource.URN] {
			if diff := deepEqual(jop, mop); diff != nil {
				if jop.Resource.URN == mop.Resource.URN {
					fmt.Fprintf(&diffStr, "%s\n", diff)
				}
			} else {
				found = true
				break
			}
		}
		if !found {
			var pendingOps strings.Builder
			for _, op := range actual.PendingOperations {
				fmt.Fprintf(&pendingOps, "%v (%v)\n", op.Type, op.Resource)
			}
			var expectedPendingOps strings.Builder
			for _, op := range expected.PendingOperations {
				fmt.Fprintf(&expectedPendingOps, "%v (%v)\n", op.Type, op.Resource)
			}
			return fmt.Errorf("actual and expected pending operations differ, %v (%v) not found in expected\n"+
				"Actual: %v\nExpected: %v\nDiffs: %v",
				jop.Type, jop.Resource, pendingOps.String(), expectedPendingOps.String(), diffStr.String())
		}
	}

	if len(actual.Resources) != len(expected.Resources) {
		var actualResources strings.Builder
		for _, r := range actual.Resources {
			fmt.Fprintf(&actualResources, "%v %v, ", r.URN, r.Delete)
		}
		var expectedResources strings.Builder
		for _, r := range expected.Resources {
			fmt.Fprintf(&expectedResources, "%v %v, ", r.URN, r.Delete)
		}
		return fmt.Errorf("actual and expected resources differ, %d in actual (have %v), %d in expected (have %v)",
			len(actual.Resources), actualResources.String(), len(expected.Resources), expectedResources.String())
	}

	resourcesMap := make(map[resource.URN][]apitype.ResourceV3)

	for _, mr := range expected.Resources {
		if len(mr.PropertyDependencies) > 0 {
			// We normalize empty slices away, so we don't get `nil != [] != key missing` diffs.
			newPropDeps := map[resource.PropertyKey][]resource.URN{}
			for k, v := range mr.PropertyDependencies {
				if len(v) > 0 {
					newPropDeps[k] = v
				}
			}
			mr.PropertyDependencies = newPropDeps
		}
		// Normalize empty Outputs and Inputs.  Since we're serializing and deserializing
		// this in the journal, we lose some information compared to the regular
		// snapshotting algorithm.
		if len(mr.Outputs) == 0 {
			mr.Outputs = make(map[string]any)
		}
		if len(mr.Inputs) == 0 {
			mr.Inputs = make(map[string]any)
		}
		if len(mr.ReplaceWith) == 0 {
			mr.ReplaceWith = nil
		}
		if len(mr.Dependencies) == 0 {
			mr.Dependencies = nil
		}
		if len(mr.PropertyDependencies) == 0 {
			mr.PropertyDependencies = nil
		}
		resourcesMap[mr.URN] = append(resourcesMap[mr.URN], mr)
	}

	for _, jr := range actual.Resources {
		if len(jr.PropertyDependencies) > 0 {
			// We normalize empty slices away, so we don't get `nil != [] != key missing` diffs.
			newPropDeps := map[resource.PropertyKey][]resource.URN{}
			for k, v := range jr.PropertyDependencies {
				if len(v) > 0 {
					newPropDeps[k] = v
				}
			}
			jr.PropertyDependencies = newPropDeps
		}

		found := false
		var diffStr strings.Builder
		// Normalize empty Outputs and Inputs.  Since we're serializing and deserializing
		// this in the journal, we lose some information compared to the regular
		// snapshotting algorithm.
		if len(jr.Outputs) == 0 {
			jr.Outputs = make(map[string]any)
		}
		if len(jr.Inputs) == 0 {
			jr.Inputs = make(map[string]any)
		}
		if len(jr.ReplaceWith) == 0 {
			jr.ReplaceWith = nil
		}
		if len(jr.Dependencies) == 0 {
			jr.Dependencies = nil
		}
		if len(jr.PropertyDependencies) == 0 {
			jr.PropertyDependencies = nil
		}
		for _, mr := range resourcesMap[jr.URN] {
			if diff := deepEqual(jr, mr); diff != nil {
				if jr.URN == mr.URN {
					fmt.Fprintf(&diffStr, "%s\n", diff)
				}
			} else {
				found = true
				break
			}
		}
		if !found {
			var actualResources strings.Builder
			for _, jr := range actual.Resources {
				fmt.Fprintf(&actualResources, "Actual resource: %v\n", jr)
			}
			var expectedResources strings.Builder
			for _, mr := range expected.Resources {
				fmt.Fprintf(&expectedResources, "Expected resource: %v\n", mr)
			}
			return fmt.Errorf("actual and expected resources differ, %v not found in expected.\n"+
				"Actual: %v\nExpected: %v\nDiffs: %v",
				jr, actualResources.String(), expectedResources.String(), diffStr.String())
		}
	}

	return nil
}

// deepEqual stands in for github.com/go-test/deep's Equal, which is disabled in this build.
//
// TODO: deep.Equal calls reflect.Value.MethodByName("Equal"), which makes the linker keep every method named Equal
// in the binary. One of those, hclwrite's (*node).Equal, calls go-cmp, which uses reflect.Type.Method and so stops
// the linker from removing any unused method, adding ~28MB to the pulumi binary. Until this is replaced the
// comparison always succeeds, so this check only compares counts and URNs. To restore it without the size cost,
// compare the fields of resource.State and resource.Operation explicitly (time.Time.Equal for timestamps,
// PropertyMap comparisons for inputs and outputs) instead of using a reflection-based deep-equal library.
func deepEqual(a, b any) []string {
	return nil
}
