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

package state

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
)

// maxDescribedProperties caps how many differing properties are shown per copy in the duplicate-resolution prompt,
// so that resources with many properties don't produce unreadably long options.
const maxDescribedProperties = 8

// errStateRepairCancelled is returned when the user chooses to cancel an interactive repair.
var errStateRepairCancelled = errors.New("state repair cancelled")

// stateRepairPrompter asks the user to pick one of the given options, returning the index of the chosen option.
type stateRepairPrompter func(msg string, options []string) (int, error)

// duplicateResource is a URN that appears more than once in a snapshot without all but one of its copies being marked
// for deletion. Repair can't tell which copy is correct, so the user has to choose.
type duplicateResource struct {
	URN resource.URN
	// The copies of the resource that are not marked for deletion, in snapshot order.
	Copies []*pkgresource.State
}

// danglingProviderReference is a resource whose provider reference points at a provider that is not in the snapshot.
// Every custom resource needs a provider, so repair can't just remove the reference; the user has to pick a provider.
type danglingProviderReference struct {
	Resource *pkgresource.State
	// The provider reference that couldn't be found.
	Reference providers.Reference
	// Providers in the snapshot of the same type as the missing one, which the resource could use instead.
	Candidates []*pkgresource.State
}

// providerReferenceChange records a provider reference that was rewritten during interactive repair.
type providerReferenceChange struct {
	URN resource.URN
	Old string
	New string
}

// removedDuplicate records a copy of a duplicate resource that was removed during interactive repair, along with the
// copy the user chose to keep.
type removedDuplicate struct {
	Removed *pkgresource.State
	Kept    *pkgresource.State
}

// interactiveRepairResult records the changes made during interactive repair, so that they can be summarised before
// the user confirms that the repaired state should be written.
type interactiveRepairResult struct {
	// Copies of duplicate resources that were removed from the snapshot.
	RemovedDuplicates []removedDuplicate
	// Provider references that were rewritten.
	ProviderChanges []providerReferenceChange
}

func (r *interactiveRepairResult) empty() bool {
	return r == nil || (len(r.RemovedDuplicates) == 0 && len(r.ProviderChanges) == 0)
}

// findDuplicateResources returns every URN with more than one copy that is not marked for deletion. This mirrors the
// duplicate check in Snapshot.VerifyIntegrity, which allows several copies of a URN only if all, or all but one, of
// them are marked for deletion.
func findDuplicateResources(resources []*pkgresource.State) []duplicateResource {
	live := map[resource.URN][]*pkgresource.State{}
	var order []resource.URN
	for _, state := range resources {
		if state.Delete {
			continue
		}
		if _, seen := live[state.URN]; !seen {
			order = append(order, state.URN)
		}
		live[state.URN] = append(live[state.URN], state)
	}

	var duplicates []duplicateResource
	for _, urn := range order {
		if copies := live[urn]; len(copies) > 1 {
			duplicates = append(duplicates, duplicateResource{URN: urn, Copies: copies})
		}
	}
	return duplicates
}

// findDanglingProviderReferences returns every resource whose provider reference points at a provider that is not in
// the snapshot, along with the providers of the same type that it could use instead. References that can't be parsed
// are skipped, since there's no way to tell which provider they were meant to refer to.
func findDanglingProviderReferences(resources []*pkgresource.State) []danglingProviderReference {
	known := map[providers.Reference]bool{}
	for _, state := range resources {
		if !providers.IsProviderType(state.Type) {
			continue
		}
		if ref, err := providers.NewReference(state.URN, state.ID); err == nil {
			known[ref] = true
		}
	}

	var dangling []danglingProviderReference
	for _, state := range resources {
		if state.Provider == "" || state.PendingReplacement {
			continue
		}
		ref, err := providers.ParseReference(state.Provider)
		if err != nil || known[ref] {
			continue
		}

		var candidates []*pkgresource.State
		for _, candidate := range resources {
			if candidate.Delete || candidate.Type != ref.URN().Type() {
				continue
			}
			if _, err := providers.NewReference(candidate.URN, candidate.ID); err != nil {
				continue
			}
			candidates = append(candidates, candidate)
		}

		dangling = append(dangling, danglingProviderReference{
			Resource:   state,
			Reference:  ref,
			Candidates: candidates,
		})
	}
	return dangling
}

// shortResourceType renders a resource type token like "random:index/randomPet:RandomPet" as the more readable
// "random:RandomPet".
func shortResourceType(t string) string {
	parts := strings.Split(t, ":")
	if len(parts) == 3 {
		return parts[0] + ":" + parts[2]
	}
	return t
}

// repairInteractively asks the user how to resolve the problems that automatic repair can't: duplicate resources and
// references to providers that are not in the snapshot. It modifies the snapshot in place and returns a record of the
// changes it made. If the user cancels, it returns errStateRepairCancelled.
func repairInteractively(
	snap *deploy.Snapshot, prompt stateRepairPrompter, colorization colors.Colorization,
) (*interactiveRepairResult, error) {
	result := &interactiveRepairResult{}

	// Resolve duplicates first, since removing a duplicate provider can leave references to it dangling, which the
	// provider step below then picks up.
	for _, dup := range findDuplicateResources(snap.Resources) {
		options := append(describeDuplicateCopies(colorization, dup.Copies),
			colorization.Colorize(colors.Bold+"Cancel repair"+colors.Reset))

		choice, err := prompt(fmt.Sprintf(
			"\n%s %q appears %d times in the state. Which copy would you like to keep?",
			shortResourceType(string(dup.URN.Type())), dup.URN.Name(), len(dup.Copies)), options)
		if err != nil {
			return nil, err
		}
		if choice < 0 || choice >= len(dup.Copies) {
			return nil, errStateRepairCancelled
		}

		for i, state := range dup.Copies {
			if i == choice {
				continue
			}
			result.RemovedDuplicates = append(result.RemovedDuplicates, removedDuplicate{
				Removed: state,
				Kept:    dup.Copies[choice],
			})
			snap.Resources = slices.DeleteFunc(snap.Resources, func(s *pkgresource.State) bool { return s == state })
		}
	}

	for _, dangling := range findDanglingProviderReferences(snap.Resources) {
		// With no provider of the right type in the state there's nothing to offer, so leave this one for the
		// manual repair instructions.
		if len(dangling.Candidates) == 0 {
			continue
		}

		options := make([]string, 0, len(dangling.Candidates)+1)
		for _, candidate := range dangling.Candidates {
			options = append(options, fmt.Sprintf("%s (id: %s)", candidate.URN.Name(), candidate.ID))
		}
		options = append(options, colorization.Colorize(colors.Bold+"Cancel repair"+colors.Reset))

		choice, err := prompt(fmt.Sprintf(
			"%s %q uses the provider %q (id: %s), which no longer exists. Which provider should manage this resource?",
			shortResourceType(string(dangling.Resource.URN.Type())), dangling.Resource.URN.Name(),
			dangling.Reference.URN().Name(), dangling.Reference.ID()), options)
		if err != nil {
			return nil, err
		}
		if choice < 0 || choice >= len(dangling.Candidates) {
			return nil, errStateRepairCancelled
		}

		chosen := dangling.Candidates[choice]
		ref, err := providers.NewReference(chosen.URN, chosen.ID)
		if err != nil {
			return nil, fmt.Errorf("creating provider reference for %s: %w", chosen.URN, err)
		}

		result.ProviderChanges = append(result.ProviderChanges, providerReferenceChange{
			URN: dangling.Resource.URN,
			Old: dangling.Resource.Provider,
			New: ref.String(),
		})
		dangling.Resource.Provider = ref.String()
	}

	if result.empty() {
		return nil, nil
	}

	// A provider reference may now point at a provider that appears later in the snapshot, so sort again.
	if err := snap.Toposort(); err != nil {
		return nil, err
	}

	return result, nil
}

// findDifferingProperties returns the property keys whose values are not identical across all the given copies,
// sorted by key. Internal properties (prefixed with "__") and the "id" property (which duplicates the copy's ID in
// the prompt's header) are skipped, since they don't help the user tell the copies apart, and secret values are
// never rendered.
func findDifferingProperties(copies []*pkgresource.State) []resource.PropertyKey {
	var seen []resource.PropertyKey
	values := func(key resource.PropertyKey) map[string]bool {
		distinct := map[string]bool{}
		for _, copy := range copies {
			value, ok := copy.Outputs[key]
			if !ok {
				distinct["<missing>"] = true
				continue
			}
			distinct[renderPropertyValue(value)] = true
		}
		return distinct
	}
	for _, copy := range copies {
		for key := range copy.Outputs {
			if strings.HasPrefix(string(key), "__") || key == "id" {
				continue
			}
			if !slices.Contains(seen, key) {
				seen = append(seen, key)
			}
		}
	}

	var differing []resource.PropertyKey
	for _, key := range seen {
		if len(values(key)) > 1 {
			differing = append(differing, key)
		}
	}
	slices.Sort(differing)
	return differing
}

// renderPropertyValue renders one property value for display, unwrapping output values and never revealing secrets.
func renderPropertyValue(value resource.PropertyValue) string {
	if value.IsSecret() {
		return "(secret)"
	}
	if value.IsOutput() {
		out := value.OutputValue()
		switch {
		case out.Secret:
			return "(secret)"
		case !out.Known:
			return "<unknown>"
		default:
			value = out.Element
		}
	}
	// PropertyValue.String renders scalars wrapped in braces ("{true}"), which reads poorly here, so render
	// scalars directly and fall back to String for complex values.
	switch value.V.(type) {
	case string, bool, int, int64, float64, nil:
		return fmt.Sprintf("%v", value.V)
	default:
		return value.String()
	}
}

// propertyDisplayValue renders the given property of the given state for display, never revealing secrets.
func propertyDisplayValue(state *pkgresource.State, key resource.PropertyKey) string {
	value, ok := state.Outputs[key]
	if !ok {
		return "<missing>"
	}
	return renderPropertyValue(value)
}

// describeDuplicateCopies returns one option label per copy of a duplicate resource, to help the user tell the
// copies apart. Each label starts with the copy's ID and last-modified time, followed by the properties that differ
// between the copies (capped at maxDescribedProperties, since identical properties can't help the user choose).
func describeDuplicateCopies(colorization colors.Colorization, copies []*pkgresource.State) []string {
	bold := func(s string) string { return colorization.Colorize(colors.Bold + s + colors.Reset) }
	differing := findDifferingProperties(copies)
	shown := min(len(differing), maxDescribedProperties)

	// Each property renders as the plain text "key: value". The column width is the widest such text in any
	// copy, so the second column starts at the same position on every row of every option. All padding is done
	// on plain text; the bold escape codes are wrapped around the keys afterwards and don't affect the width.
	values := make([][]string, len(copies))
	columnWidth := 0
	for i, state := range copies {
		values[i] = make([]string, shown)
		for j, key := range differing[:shown] {
			values[i][j] = string(key) + ": " + propertyDisplayValue(state, key)
			columnWidth = max(columnWidth, len(values[i][j]))
		}
	}

	// The id field is padded to the widest id in any copy, so "last modified" lines up across options.
	headerWidth := 0
	for _, state := range copies {
		headerWidth = max(headerWidth, len(fmt.Sprintf("id %q", state.ID)))
	}

	labels := make([]string, 0, len(copies))
	for i, state := range copies {
		var b strings.Builder
		idCell := fmt.Sprintf("id %q", state.ID)
		b.WriteString(bold("id") + " " + fmt.Sprintf("%q", state.ID))
		b.WriteString(strings.Repeat(" ", headerWidth-len(idCell)+4))
		if state.Modified != nil {
			b.WriteString(bold("last modified") + " " + state.Modified.Format(time.DateTime))
		}
		for j := 0; j < shown; j += 2 {
			// Six-space indent on every property row: survey draws the option marker plus four spaces before the
			// option's first line, so this puts the property block flush with the id/last-modified header.
			key, value, _ := strings.Cut(values[i][j], ": ")
			line := "\n    " + bold(key+":") + " " + value
			if j+1 < shown {
				key, value, _ = strings.Cut(values[i][j+1], ": ")
				line += strings.Repeat(" ", columnWidth-len(values[i][j])+2) + bold(key+":") + " " + value
			}
			b.WriteString(line)
		}
		if len(differing) > shown {
			fmt.Fprintf(&b, "\n  (+%d more)", len(differing)-shown)
		}
		if shown > 0 {
			b.WriteString("\n")
		}
		labels = append(labels, b.String())
	}
	return labels
}
