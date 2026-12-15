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

package refprovider

import (
	"github.com/pulumi/pulumi/sdk/v3/go/property"
)

// [spec:wire-null-and-secret]
// inspectOptionalString demonstrates how a provider distinguishes absent,
// plain null, secret-wrapped null, empty string, and known string values
// after propertyrpc.Unmarshal.
func inspectOptionalString(m property.Map, key string) (val string, present, isNull, secret bool) {
	v, ok := m.GetOk(key)
	if !ok {
		return "", false, false, false
	}
	secret = v.IsSecret()
	if v.IsNull() {
		// Plain null (secret == false) is distinct from a secret-wrapped null (secret == true).
		return "", true, true, secret
	}
	if v.IsString() {
		return v.AsString(), true, false, secret
	}
	return "", true, false, secret
}

// [/spec:wire-null-and-secret]

// [spec:wire-unknown]
// validateKnownString tolerates Unknown (computed) values during preview
// and validates concrete string values once known.
func validateKnownString(v property.Value) (ok bool) {
	if v.IsComputed() {
		return true
	}
	return v.IsString()
}

// [/spec:wire-unknown]

// [spec:wire-asset-hash]
// assetsEqual compares two Asset values by SHA-256 hash and secretness so Diff
// works even when the engine elides literal asset contents on the wire.
func assetsEqual(oldVal, newVal property.Value) bool {
	if oldVal.IsSecret() != newVal.IsSecret() {
		return false
	}
	if !oldVal.IsAsset() || !newVal.IsAsset() {
		return oldVal.Equals(newVal)
	}
	oldHash := oldVal.AsAsset().Hash
	newHash := newVal.AsAsset().Hash
	if oldHash == "" || newHash == "" {
		return oldVal.Equals(newVal)
	}
	return oldHash == newHash
}

// [/spec:wire-asset-hash]
