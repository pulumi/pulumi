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

package convert

import (
	"context"
	"sync"
)

// cacheKey identifies a cached mapping by the ecosystem it was requested for, the source provider name and the hint.
// All three matter: the same provider name can resolve to different mappings under different ecosystems, and two
// packages can map the same provider name. For example, the "google" and "google-beta" parameterizations of the
// "terraform-provider" plugin both map the "google" Terraform provider, each to its own Pulumi package.
type cacheKey struct {
	ecosystem string
	provider  string
	hint      hintKey
}

// hintKey is the comparable form of a *MapperPackageHint. The zero value stands for a nil hint. A non-nil
// parameterization always has a non-empty paramVersion, so it never collides with a nil parameterization.
type hintKey struct {
	pluginName   string
	paramName    string
	paramVersion string
	paramValue   string
}

func newHintKey(hint *MapperPackageHint) hintKey {
	if hint == nil {
		return hintKey{}
	}
	key := hintKey{pluginName: hint.PluginName}
	if p := hint.Parameterization; p != nil {
		key.paramName = p.Name
		key.paramVersion = p.Version.String()
		key.paramValue = string(p.Value)
	}
	return key
}

// cachingMapper wraps another Mapper, caching the results of GetMapping calls by (ecosystem, source provider, hint).
type cachingMapper struct {
	// The underlying Mapper to which calls will be delegated when there is no cache hit.
	mapper Mapper

	// A cache of provider mappings, keyed by (ecosystem, source provider name, hint).
	entries map[cacheKey][]byte

	// Mutex to protect concurrent access to the entries map
	mu sync.RWMutex
}

// NewCachingMapper creates a new caching mapper backed by the given Mapper.
func NewCachingMapper(mapper Mapper) Mapper {
	return &cachingMapper{
		mapper:  mapper,
		entries: map[cacheKey][]byte{},
	}
}

// Implements Mapper.GetMapping. Returned results are cached by (ecosystem, source provider, hint) key.
func (m *cachingMapper) GetMapping(
	ctx context.Context,
	provider string,
	hint *MapperPackageHint,
	ecosystem string,
) ([]byte, error) {
	entryKey := cacheKey{ecosystem: ecosystem, provider: provider, hint: newHintKey(hint)}

	m.mu.RLock()
	mapping, ok := m.entries[entryKey]
	m.mu.RUnlock()

	if ok {
		return mapping, nil
	}

	mapping, err := m.mapper.GetMapping(ctx, provider, hint, ecosystem)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	m.entries[entryKey] = mapping
	m.mu.Unlock()

	return mapping, nil
}
