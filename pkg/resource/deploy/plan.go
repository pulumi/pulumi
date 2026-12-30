// Copyright 2022, Pulumi Corporation.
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

package deploy

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mitchellh/copystructure"

	"github.com/pulumi/pulumi/pkg/v3/display"
	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/slice"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/version"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/pulumi/pulumi/sdk/v3/go/propertyprint"
)

func init() {
	// property.Map and property.Value have unexported fields that copystructure can't traverse. Both types have
	// immutable, copy-on-write semantics, so a shallow copy is safe.
	copystructure.Copiers[reflect.TypeFor[property.Map]()] = func(v any) (any, error) {
		return v, nil
	}
	copystructure.Copiers[reflect.TypeFor[property.Value]()] = func(v any) (any, error) {
		return v, nil
	}
}

// A Plan is a mapping from URNs to ResourcePlans. The plan defines an expected set of resources and the expected
// inputs and operations for each. The inputs and operations are treated as constraints, and may allow for inputs or
// operations that do not exactly match those recorded in the plan. In the case of inputs, unknown values in the plan
// accept any value (including no value) as valid. For operations, a same step is allowed in place of an update or
// a replace step, and an update is allowed in place of a replace step. All resource options are required to match
// exactly.
type Plan struct {
	ResourcePlans map[resource.URN]*ResourcePlan
	Manifest      Manifest
	// The configuration in use during the plan.
	Config config.Map
}

func NewPlan(config config.Map) Plan {
	manifest := Manifest{
		Time:    time.Now(),
		Version: version.Version,
		// Plugins: sm.plugins, - Explicitly dropped, since we don't use the plugin list in the manifest anymore.
	}
	manifest.Magic = manifest.NewMagic()

	return Plan{
		ResourcePlans: make(map[resource.URN]*ResourcePlan),
		Manifest:      manifest,
		Config:        config,
	}
}

// Clone makes a deep copy of the given plan and returns a pointer to the clone.
func (plan *Plan) Clone() *Plan {
	// Force initialization of time.Local before copying the plan structure. `Plan`
	// contains a time.Time field, which contains a pointer to time.Location, which is set
	// to time.Local if we're using `time.Now()`. time.Local is a global variable that's
	// uninitialized until the first time its name is accessed, which can happen, e.g. when
	// logging.  If time.Local is uninitialized while copystructure.Copy() is called, the
	// they can race against eachother, causing https://github.com/pulumi/pulumi/issues/21681.
	//
	// It can also lead to the plans containing time.Time field to have the wrong location
	// set. We work around this issue by accessing time.Local here, which forces it to be
	// initialized before copying the plan, stopping both the race, and the possibility
	// of the location being uninitialized in the copied plan.
	_ = time.Local.String()

	return copystructure.Must(copystructure.Copy(plan)).(*Plan)
}

// PlanDiff holds the results of diffing two object property maps.
type PlanDiff struct {
	Adds    property.Map // the resource's properties we expect to add.
	Deletes []string     // the resource's properties we expect to delete.
	Updates property.Map // the resource's properties we expect to update.
}

// Returns true if the Deletes array contains the given key
func (planDiff *PlanDiff) ContainsDelete(key string) bool {
	return slices.Contains(planDiff.Deletes, key)
}

func renderValue(v property.Value, showSecrets bool) string {
	var sb strings.Builder
	if err := propertyprint.Value(&sb, v, showSecrets); err != nil {
		return fmt.Sprintf("<error: %v>", err)
	}
	return sb.String()
}

func (planDiff *PlanDiff) MakeError(
	key string,
	actualOperation string,
	actualValue *property.Value,
	showSecrets bool,
) string {
	// diff wants to do 'actualOperation' (one of '+', '~', '-', '=') but plan differs. This function looks up what
	// key wanted to do to print a more useful error message

	// See if the plan was an add, remove, update, or nothing to give a better error message
	var expectedOperation string
	var expectedValue *property.Value
	if expected, has := planDiff.Adds.GetOk(key); has {
		expectedValue = &expected
		expectedOperation = "+"
	} else if expected, has := planDiff.Updates.GetOk(key); has {
		expectedValue = &expected
		expectedOperation = "~"
	} else if planDiff.ContainsDelete(key) {
		expectedOperation = "-"
	} else {
		expectedOperation = "="
	}
	diff := ""
	if actualValue != nil && expectedValue != nil {
		diff = "[" + renderValue(*expectedValue, showSecrets) + "!=" + renderValue(*actualValue, showSecrets) + "]"
	} else if actualValue != nil {
		diff = "[" + renderValue(*actualValue, showSecrets) + "]"
	} else if expectedValue != nil {
		diff = "[" + renderValue(*expectedValue, showSecrets) + "]"
	}
	return expectedOperation + actualOperation + key + diff
}

// Goal is a desired state for a resource object.  Normally it represents a subset of the resource's state expressed by
// a program, however if Output is true, it represents a more complete, post-deployment view of the state.
type GoalPlan struct {
	// the type of resource.
	Type tokens.Type
	// the name for the resource's URN.
	Name string
	// true if this resource is custom, managed by a plugin.
	Custom bool
	// the resource's checked input properties we expect to change.
	InputDiff PlanDiff
	// the resource's output properties we expect to change (only set for RegisterResourceOutputs)
	OutputDiff PlanDiff
	// an optional parent URN for this resource.
	Parent resource.URN
	// true to protect this resource from deletion.
	Protect bool
	// true if this resource should be retained in the cloud provider when deleted. Nil for plans that predate this
	// field, in which case it is not checked.
	RetainOnDelete *bool
	// dependencies of this resource object.
	Dependencies []resource.URN
	// the provider to use for this resource.
	Provider string
	// the set of dependencies that affect each property.
	PropertyDependencies map[resource.PropertyKey][]resource.URN
	// true if this resource should be deleted prior to replacement.
	DeleteBeforeReplace *bool
	// a list of property names to ignore during changes.
	IgnoreChanges []string
	// outputs that should always be treated as secrets.
	AdditionalSecretOutputs []resource.PropertyKey
	// Structured Alias objects to be assigned to this resource
	Aliases []resource.Alias
	// the expected ID of the resource, if any.
	ID resource.ID
	// an optional config object for resource options
	CustomTimeouts resource.CustomTimeouts
}

// isInternalPlanKey reports whether a property key is internal and should be excluded from plan constraints. Providers
// may inject bookkeeping properties like "__defaults" during Check whose values are not stable across runs, so treating
// them as plan constraints would produce spurious plan violations.
func isInternalPlanKey(key string) bool {
	return strings.HasPrefix(key, "_")
}

func NewPlanDiff(inputDiff *property.ObjectDiff) PlanDiff {
	var diff PlanDiff
	if inputDiff != nil {
		adds := make(map[string]property.Value)
		for k, v := range inputDiff.Adds {
			if isInternalPlanKey(k) {
				continue
			}
			adds[k] = v
		}
		updates := make(map[string]property.Value)
		for k := range inputDiff.Updates {
			if isInternalPlanKey(k) {
				continue
			}
			updates[k] = inputDiff.Updates[k].New
		}
		deletes := make([]string, 0, len(inputDiff.Deletes))
		for k := range inputDiff.Deletes {
			if isInternalPlanKey(k) {
				continue
			}
			deletes = append(deletes, k)
		}

		diff = PlanDiff{Adds: property.NewMap(adds), Deletes: deletes, Updates: property.NewMap(updates)}
	}

	return diff
}

func NewGoalPlan(inputDiff *property.ObjectDiff, goal *pkgresource.Goal) *GoalPlan {
	if goal == nil {
		return nil
	}

	diff := NewPlanDiff(inputDiff)

	var protect bool
	if goal.Protect != nil {
		protect = *goal.Protect
	}

	var retainOnDelete bool
	if goal.RetainOnDelete != nil {
		retainOnDelete = *goal.RetainOnDelete
	}

	return &GoalPlan{
		Type:                    goal.Type,
		Name:                    goal.Name,
		Custom:                  goal.Custom,
		InputDiff:               diff,
		OutputDiff:              PlanDiff{},
		Parent:                  goal.Parent,
		Protect:                 protect,
		RetainOnDelete:          &retainOnDelete,
		Dependencies:            goal.Dependencies,
		Provider:                goal.Provider,
		PropertyDependencies:    goal.PropertyDependencies,
		DeleteBeforeReplace:     goal.DeleteBeforeReplace,
		IgnoreChanges:           goal.IgnoreChanges,
		AdditionalSecretOutputs: goal.AdditionalSecretOutputs,
		Aliases:                 goal.Aliases,
		ID:                      goal.ID,
		CustomTimeouts:          goal.CustomTimeouts,
	}
}

// A ResourcePlan represents the planned goal state and resource operations for a single resource. The operations are
// ordered.
type ResourcePlan struct {
	Goal    *GoalPlan
	Ops     []display.StepOp
	Outputs property.Map
	// The random byte seed used for resource goal.
	Seed []byte
}

func (rp *ResourcePlan) diffURNs(a, b []resource.URN) (message string, changed bool) {
	stringsA := slice.Cast[string](a)
	stringsB := slice.Cast[string](b)
	return rp.diffStringSets(stringsA, stringsB)
}

func (rp *ResourcePlan) diffPropertyKeys(a, b []resource.PropertyKey) (message string, changed bool) {
	return rp.diffStringSets(slice.Cast[string](a), slice.Cast[string](b))
}

func (rp *ResourcePlan) diffStringSets(a, b []string) (message string, changed bool) {
	setA := map[string]struct{}{}
	for _, s := range a {
		setA[s] = struct{}{}
	}

	setB := map[string]struct{}{}
	for _, s := range b {
		setB[s] = struct{}{}
	}

	var adds, deletes []string
	for s := range setA {
		if _, has := setB[s]; !has {
			deletes = append(deletes, s)
		}
	}
	for s := range setB {
		if _, has := setA[s]; !has {
			adds = append(adds, s)
		}
	}

	if len(adds) == 0 && len(deletes) == 0 {
		return "", false
	}

	sort.Strings(adds)
	sort.Strings(deletes)

	if len(adds) != 0 {
		message = fmt.Sprintf("added %v", strings.Join(adds, ", "))
	}
	if len(deletes) != 0 {
		if len(adds) != 0 {
			message += "; "
		}
		message += fmt.Sprintf("deleted %v", strings.Join(deletes, ", "))
	}
	return message, true
}

func (rp *ResourcePlan) diffAliases(a, b []resource.Alias) (message string, changed bool) {
	setA := map[resource.Alias]struct{}{}
	for _, s := range a {
		setA[s] = struct{}{}
	}

	setB := map[resource.Alias]struct{}{}
	for _, s := range b {
		setB[s] = struct{}{}
	}

	var adds, deletes []string
	for s := range setA {
		if _, has := setB[s]; !has {
			deletes = append(deletes, fmt.Sprintf("%v", s))
		}
	}
	for s := range setB {
		if _, has := setA[s]; !has {
			adds = append(adds, fmt.Sprintf("%v", s))
		}
	}

	if len(adds) == 0 && len(deletes) == 0 {
		return "", false
	}

	sort.Strings(adds)
	sort.Strings(deletes)

	if len(adds) != 0 {
		message = fmt.Sprintf("added %v", strings.Join(adds, ", "))
	}
	if len(deletes) != 0 {
		if len(adds) != 0 {
			message += "; "
		}
		message += fmt.Sprintf("deleted %v", strings.Join(deletes, ", "))
	}
	return message, true
}

// This is similar to ResourcePlan.checkGoal but for the case we're we don't have a goal saved.
// This simple checks that we're not changing anything.
func checkMissingPlan(
	oldState *pkgresource.State,
	newInputs property.Map,
	programGoal *pkgresource.Goal,
	showSecrets bool,
) error {
	// We new up a fake ResourcePlan that matches the old state and then simply call checkGoal on it.
	goal := &GoalPlan{
		Type:                    oldState.Type,
		Name:                    oldState.URN.Name(),
		Custom:                  oldState.Custom,
		InputDiff:               PlanDiff{},
		OutputDiff:              PlanDiff{},
		Parent:                  oldState.Parent,
		Protect:                 oldState.Protect,
		RetainOnDelete:          &oldState.RetainOnDelete,
		Dependencies:            oldState.Dependencies,
		Provider:                oldState.Provider,
		PropertyDependencies:    oldState.PropertyDependencies,
		DeleteBeforeReplace:     nil,
		IgnoreChanges:           nil,
		AdditionalSecretOutputs: oldState.AdditionalSecretOutputs,
		Aliases:                 oldState.GetAliases(),
		ID:                      "",
		CustomTimeouts:          oldState.CustomTimeouts,
	}

	rp := ResourcePlan{Goal: goal}
	return rp.checkGoal(resource.FromResourcePropertyMap(oldState.Inputs), newInputs, programGoal, showSecrets)
}

func checkDiff(olds, news property.Map, planDiff PlanDiff, showSecrets bool) error {
	equals := func(a, b property.Value) bool {
		return a.Equals(b, property.EqualRelaxComputed)
	}

	changes := []string{}
	var diff *property.ObjectDiff
	if diff = olds.Diff(news); diff != nil {
		// Check that any adds are in the goal for adds
		for k, actual := range diff.Adds {
			if isInternalPlanKey(k) {
				continue
			}
			if expected, has := planDiff.Adds.GetOk(k); has {
				if !equals(expected, actual) {
					// diff wants to add this with value X but constraint wants to add with value Y
					changes = append(changes, planDiff.MakeError(k, "+", &actual, showSecrets))
				}
			} else {
				// diff wants to add this, but not listed as an add in the constraints
				changes = append(changes, planDiff.MakeError(k, "+", &actual, showSecrets))
			}
		}

		// Check that any removes are in the goal for removes
		for k := range diff.Deletes {
			if isInternalPlanKey(k) {
				continue
			}
			if !planDiff.ContainsDelete(k) {
				// diff wants to delete this, but not listed as a delete in the constraints

				// Check if this was recorded as an Update with <computed>
				if expected, has := planDiff.Updates.GetOk(k); has {
					if expected.IsComputed() {
						// This was planned as an Update to <computed> it probably resolved to undefined and so became
						// a delete, this is not a plan violation
					} else {
						// diff wants to delete this, plan wants to update it
						changes = append(changes, planDiff.MakeError(k, "-", nil, showSecrets))
					}
				} else {
					// diff wants to delete this, but not listed as a delete in the constraints
					changes = append(changes, planDiff.MakeError(k, "-", nil, showSecrets))
				}
			}
		}

		// Check that any changes are in the goal for changes or adds
		// "or adds" is because if our constraint says to add K=V and someone has already
		// added K=W we don't consider it a constraint violation to update K to V.
		// This is similar to how if we have a Create resource constraint we don't consider it
		// a violation to just update it instead of creating it.
		for k, v := range diff.Updates {
			if isInternalPlanKey(k) {
				continue
			}
			actual := v.New
			if expected, has := planDiff.Updates.GetOk(k); has {
				if !equals(expected, actual) {
					// diff wants to change this with value X but constraint wants to change with value Y
					changes = append(changes, planDiff.MakeError(k, "~", &actual, showSecrets))
				}
			} else if expected, has := planDiff.Adds.GetOk(k); has {
				if !equals(expected, actual) {
					// diff wants to change this with value X but constraint wants to add with value Y
					changes = append(changes, planDiff.MakeError(k, "~", &actual, showSecrets))
				}
			} else {
				// diff wants to update this, but not listed as an update in the constraints
				changes = append(changes, planDiff.MakeError(k, "~", &actual, showSecrets))
			}
		}
	} else {
		// No diff, just new up an empty ObjectDiff for checks below
		diff = &property.ObjectDiff{}
	}

	// Symmetric check, check that the constraints didn't expect things to happen that aren't in the new inputs

	for k, expected := range planDiff.Adds.All() {
		// We expected an add, make sure the value is in the new inputs.
		// That means it's either an add, update, or a same, both are ok for an add constraint.

		// If this is in diff.Adds or diff.Updates we'll of already checked it
		_, inAdds := diff.Adds[k]
		_, inUpdates := diff.Updates[k]

		if !inAdds && !inUpdates {
			// It wasn't in the diff as an add or update so check we have a same
			if actual, has := news.GetOk(k); has {
				if !equals(expected, actual) {
					// diff wants to same this with value X but constraint wants to add with value Y
					changes = append(changes, planDiff.MakeError(k, "=", &actual, showSecrets))
				}
			} else {
				// Not a same, update or an add but constraint wants to add it

				// Check if this was <computed> origionally because that could of resolved to undefined
				// and thus it's ok to be missing, else this is a real missing property
				if !expected.IsComputed() {
					changes = append(changes, planDiff.MakeError(k, "-", nil, showSecrets))
				}
			}
		}
	}

	for k, expected := range planDiff.Updates.All() {
		// We expected an update, make sure the value is in the new inputs as an update (not an add)

		// If this is in diff.Updates we'll of already checked it
		_, inUpdates := diff.Updates[k]

		if !inUpdates {
			// Check if this was in adds, it's not ok to have an update constraint but actually do an add
			if actual, has := diff.Adds[k]; has {
				// Constraint wants to update it, but diff wants to add it
				changes = append(changes, planDiff.MakeError(k, "+", &actual, showSecrets))
			} else if actual, has := news.GetOk(k); has {
				// It wasn't in the diff as an add so check we have a same
				if !equals(expected, actual) {
					// diff wants to same this with value X but constraint wants to update with value Y
					changes = append(changes, planDiff.MakeError(k, "=", &actual, showSecrets))
				}
			} else {
				// Not a same or an update but constraint wants to update it

				// Check if this was <computed> origionally because that could of resolved to undefined
				// and thus it's ok to be missing, else this is a real missing property
				if !expected.IsComputed() {
					changes = append(changes, planDiff.MakeError(k, "-", nil, showSecrets))
				}
			}
		}
	}

	for _, k := range planDiff.Deletes {
		// We expected a delete, make sure its not present

		// If this is in diff.Deletes we'll of already checked it
		_, inDeletes := diff.Deletes[k]
		if !inDeletes {
			// See if this is an add, update, or same
			if actual, has := diff.Adds[k]; has {
				// Constraint wants to delete this but diff wants to add it
				changes = append(changes, planDiff.MakeError(k, "+", &actual, showSecrets))
			} else if actual, has := diff.Updates[k]; has {
				// Constraint wants to delete this but diff wants to update it
				changes = append(changes, planDiff.MakeError(k, "~", &actual.New, showSecrets))
			} else if actual, has := diff.Sames[k]; has {
				// Constraint wants to delete this but diff wants to leave it same
				changes = append(changes, planDiff.MakeError(k, "=", &actual, showSecrets))
			}
		}
	}

	if len(changes) > 0 {
		// Sort changes, mostly so it's easy to write tests against determinstic strings
		sort.Strings(changes)
		return fmt.Errorf("properties changed: %v", strings.Join(changes, ", "))
	}

	return nil
}

func (rp *ResourcePlan) checkOutputs(
	oldOutputs property.Map,
	newOutputs property.Map,
	showSecrets bool,
) error {
	contract.Assertf(rp.Goal != nil, "resource plan goal must be set")

	// Check that the property diffs meet the constraints set in the plan.
	return checkDiff(oldOutputs, newOutputs, rp.Goal.OutputDiff, showSecrets)
}

func (rp *ResourcePlan) checkGoal(
	oldInputs property.Map,
	newInputs property.Map,
	programGoal *pkgresource.Goal,
	showSecrets bool,
) error {
	contract.Requiref(programGoal != nil, "programGoal", "must not be nil")
	// rp.Goal may be nil, but if it isn't Type and Name should match
	if rp.Goal != nil {
		contract.Assertf(rp.Goal.Type == programGoal.Type,
			"resource plan goal type (%v) does not match program goal type (%v)", rp.Goal.Type, programGoal.Type)
		contract.Assertf(rp.Goal.Name == programGoal.Name,
			"resource plan goal name (%v) does not match program goal name (%v)", rp.Goal.Type, programGoal.Name)
	}

	if rp.Goal == nil {
		// If the plan goal is nil it expected a delete
		return errors.New("resource unexpectedly not deleted")
	}

	// Check that either both resources are custom resources or both are component resources.
	if programGoal.Custom != rp.Goal.Custom {
		// TODO(pdg-plan): wording?
		expected := "custom"
		if !rp.Goal.Custom {
			expected = "component"
		}
		return fmt.Errorf("resource kind changed (expected %v)", expected)
	}

	// Check that the provider is identical.
	if rp.Goal.Provider != programGoal.Provider {
		// Provider references are a combination of URN and ID, the latter of which may be unknown. Check for that
		// case here.
		expected, err := providers.ParseReference(rp.Goal.Provider)
		if err != nil {
			return fmt.Errorf("failed to parse provider reference %v: %w", rp.Goal.Provider, err)
		}
		actual, err := providers.ParseReference(programGoal.Provider)
		if err != nil {
			return fmt.Errorf("failed to parse provider reference %v: %w", programGoal.Provider, err)
		}
		if expected.URN() != actual.URN() || expected.ID() != providers.UnknownID {
			return fmt.Errorf("provider changed (expected %v)", rp.Goal.Provider)
		}
	}

	// Check that the parent is identical.
	if programGoal.Parent != rp.Goal.Parent {
		return fmt.Errorf("parent changed (expected %v)", rp.Goal.Parent)
	}

	// Check that the protect bit is identical.
	var protect bool
	if programGoal.Protect != nil {
		protect = *programGoal.Protect
	}
	if protect != rp.Goal.Protect {
		return fmt.Errorf("protect changed (expected %v)", rp.Goal.Protect)
	}

	// Check that the retainOnDelete bit is identical, if the plan recorded it.
	if rp.Goal.RetainOnDelete != nil {
		var retainOnDelete bool
		if programGoal.RetainOnDelete != nil {
			retainOnDelete = *programGoal.RetainOnDelete
		}
		if retainOnDelete != *rp.Goal.RetainOnDelete {
			return fmt.Errorf("retainOnDelete changed (expected %v)", *rp.Goal.RetainOnDelete)
		}
	}

	// Check that the DBR bit is identical.
	switch {
	case rp.Goal.DeleteBeforeReplace == nil && programGoal.DeleteBeforeReplace == nil:
		// OK
	case rp.Goal.DeleteBeforeReplace != nil && programGoal.DeleteBeforeReplace != nil:
		if *rp.Goal.DeleteBeforeReplace != *programGoal.DeleteBeforeReplace {
			return fmt.Errorf("deleteBeforeReplace changed (expected %v)", *rp.Goal.DeleteBeforeReplace)
		}
	default:
		expected := "no value"
		if rp.Goal.DeleteBeforeReplace != nil {
			expected = strconv.FormatBool(*rp.Goal.DeleteBeforeReplace)
		}
		return fmt.Errorf("deleteBeforeReplace changed (expected %v)", expected)
	}

	// Check that the import ID is identical.
	if rp.Goal.ID != programGoal.ID {
		return fmt.Errorf("importID changed (expected %v)", rp.Goal.ID)
	}

	// Check that the timeouts are identical.
	switch {
	case rp.Goal.CustomTimeouts.Create != programGoal.CustomTimeouts.Create:
		return fmt.Errorf("create timeout changed (expected %v)", rp.Goal.CustomTimeouts.Create)
	case rp.Goal.CustomTimeouts.Update != programGoal.CustomTimeouts.Update:
		return fmt.Errorf("update timeout changed (expected %v)", rp.Goal.CustomTimeouts.Update)
	case rp.Goal.CustomTimeouts.Delete != programGoal.CustomTimeouts.Delete:
		return fmt.Errorf("delete timeout changed (expected %v)", rp.Goal.CustomTimeouts.Delete)
	case rp.Goal.CustomTimeouts.Read != programGoal.CustomTimeouts.Read:
		return fmt.Errorf("read timeout changed (expected %v)", rp.Goal.CustomTimeouts.Read)
	}

	// Check that the ignoreChanges sets are identical.
	if message, changed := rp.diffStringSets(rp.Goal.IgnoreChanges, programGoal.IgnoreChanges); changed {
		return fmt.Errorf("ignoreChanges changed: %v", message)
	}

	// Check that the additionalSecretOutputs sets are identical.
	if message, changed := rp.diffPropertyKeys(
		rp.Goal.AdditionalSecretOutputs, programGoal.AdditionalSecretOutputs); changed {
		return fmt.Errorf("additionalSecretOutputs changed: %v", message)
	}

	// Check that the dependencies match.
	if message, changed := rp.diffURNs(rp.Goal.Dependencies, programGoal.Dependencies); changed {
		return fmt.Errorf("dependencies changed: %v", message)
	}

	// Check that the actual alias sets are identical.
	if message, changed := rp.diffAliases(rp.Goal.Aliases, programGoal.Aliases); changed {
		return fmt.Errorf("aliases changed: %v", message)
	}

	// Check that the property diffs meet the constraints set in the plan
	if err := checkDiff(oldInputs, newInputs, rp.Goal.InputDiff, showSecrets); err != nil {
		return err
	}

	// Check that the property dependencies match. Note that because it is legal for a property that is unknown in the
	// plan to be unset in the program, we allow the omission of a property from the program's dependency set.
	for k, urns := range rp.Goal.PropertyDependencies {
		if programDeps, ok := programGoal.PropertyDependencies[k]; ok {
			if message, changed := rp.diffURNs(urns, programDeps); changed {
				return fmt.Errorf("dependencies for %v changed: %v", k, message)
			}
		}
	}

	return nil
}
