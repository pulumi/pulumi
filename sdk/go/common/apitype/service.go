// Copyright 2016, Pulumi Corporation.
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

package apitype

import (
	"encoding/json"
	"fmt"

	"github.com/blang/semver"
	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
)

// An APICapability is the name of a capability or feature that a service backend
// may or may not support.
type APICapability = cloudapitype.AppAPICapability

const (
	// Deprecated. Use DeltaCheckpointUploadsV2.
	DeltaCheckpointUploads = cloudapitype.AppAPICapabilityDeltaCheckpointUploads

	// DeltaCheckpointUploads is the feature that enables the CLI to upload checkpoints
	// via the PatchUpdateCheckpointDeltaRequest API to save on network bytes.
	DeltaCheckpointUploadsV2 = cloudapitype.AppAPICapabilityDeltaCheckpointUploadsV2

	// Indicates that the service backend supports batch encryption.
	BatchEncrypt = cloudapitype.AppAPICapabilityBatchEncrypt

	// Indicates whether the service supports summarizing errors via Copilot.
	CopilotSummarizeError = cloudapitype.AppAPICapabilityCopilotSummarizeError

	// Indicates whether the service supports the Copilot explainer.
	CopilotExplainPreview = cloudapitype.AppAPICapabilityCopilotExplainPreview

	// Indicates the maximum deployment schema version that the service supports.
	DeploymentSchemaVersion = cloudapitype.AppAPICapabilityDeploymentSchemaVersion

	// Indicates whether the service supports retrieving a stack's required policy packs.
	StackPolicyPacks = cloudapitype.AppAPICapabilityStackPolicyPacks

	// APIVersion advertises the REST API version range that the service speaks, negotiated
	// via the `Accept: application/vnd.pulumi+N` header. The configuration carries the
	// server's max, min, and default API versions; see APIVersionCapabilityConfig.
	APIVersion = cloudapitype.AppAPICapabilityAPIVersion

	// NeoCLIMode advertises minimum CLI requirements for `pulumi neo`; see NeoCLIModeConfig.
	NeoCLIMode = cloudapitype.AppAPICapabilityNeoCLIMode

	// Indicates that the service supports the combined begin-update endpoint.
	BeginUpdate = cloudapitype.AppAPICapabilityBeginUpdate

	// Indicates that the service supports reading a stack's outputs directly, without
	// exporting the whole deployment.
	StackOutputs = cloudapitype.AppAPICapabilityStackOutputs

	// Indicates that the service supports stack update coherence windows.
	CoherenceWindows = cloudapitype.AppAPICapabilityCoherenceWindows

	// Indicates that the service accepts the "awaiting" update status.
	UpdateStatusAwaitingCapability = cloudapitype.AppAPICapabilityUpdateStatusAwaiting
)

type DeltaCheckpointUploadsConfigV2 struct {
	// CheckpointCutoffSizeBytes defines the size of a checkpoint file, in bytes,
	// at which the CLI should cutover to using delta checkpoint uploads.
	CheckpointCutoffSizeBytes int `json:"checkpointCutoffSizeBytes"`
}

// DeploymentSchemaVersionConfig is the configuration for the deployment-schema-version capability.
type DeploymentSchemaVersionConfig struct {
	// Version is the maximum version of the deployment schema that the service supports.
	Version int `json:"version"`
}

type NeoCLIModeConfig struct {
	// MinCLIVersion is the minimum Pulumi CLI semver required to use `pulumi neo`. Empty
	// means no minimum.
	MinCLIVersion *semver.Version `json:"minCliVersion,omitempty"`
}

// APIVersionCapabilityConfig is the configuration for the api-version capability. It advertises
// the REST API version range (negotiated via the `Accept: application/vnd.pulumi+N` header) that
// the service speaks.
type APIVersionCapabilityConfig struct {
	// MaxVersion is the highest API version the service understands.
	MaxVersion int `json:"maxVersion"`
	// MinVersion is the lowest API version the service accepts. Requests asking for a lower
	// version via the Accept header will be rejected.
	MinVersion int `json:"minVersion"`
	// DefaultVersion is the version the service assumes when the client does not send an
	// Accept header. Today this equals MaxVersion, but the two may diverge during a staged
	// rollout of a new version.
	DefaultVersion int `json:"defaultVersion"`
}

// validate checks that the version triple satisfies the required invariants:
// minVersion >= 1, maxVersion >= minVersion, and defaultVersion ∈ [minVersion, maxVersion].
// A server that advertises values outside these bounds is considered misconfigured.
func (c APIVersionCapabilityConfig) validate() error {
	if c.MinVersion < 1 {
		return fmt.Errorf("minVersion must be >= 1, got %d", c.MinVersion)
	}
	if c.MaxVersion < c.MinVersion {
		return fmt.Errorf("maxVersion (%d) must be >= minVersion (%d)", c.MaxVersion, c.MinVersion)
	}
	if c.DefaultVersion < c.MinVersion || c.DefaultVersion > c.MaxVersion {
		return fmt.Errorf(
			"defaultVersion (%d) must be in [minVersion, maxVersion] = [%d, %d]",
			c.DefaultVersion, c.MinVersion, c.MaxVersion,
		)
	}
	return nil
}

// APICapabilityConfig captures a service backend capability and any associated
// configuration that may be required for integration.
type APICapabilityConfig struct {
	Capability    APICapability   `json:"capability"`
	Version       int             `json:"version,omitempty"`
	Configuration json.RawMessage `json:"configuration,omitempty"`
}

// CapabilitiesResponse defines all feature sets that are available in the service
// backend and are therefore available for the CLI to integrate against.
type CapabilitiesResponse struct {
	Capabilities []APICapabilityConfig `json:"capabilities"`
}

// Represents the set of features a backend is capable of supporting.
// This is a user-friendly representation of the CapabilitiesResponse.
type Capabilities struct {
	// If non-nil, indicates that delta checkpoint updates are supported.
	DeltaCheckpointUpdates *DeltaCheckpointUploadsConfigV2

	// Indicates whether the service supports batch encryption.
	BatchEncryption bool

	// Indicates whether the service supports summarizing errors via Copilot.
	CopilotSummarizeErrorV1 bool

	// Indicates whether the service supports the Copilot explainer.
	CopilotExplainPreviewV1 bool

	// Indicates the maximum deployment schema version that the service supports.
	DeploymentSchemaVersion int

	// Indicates whether the service supports retrieving a stack's required policy packs.
	StackPolicyPacks bool

	// If non-nil, indicates the REST API version range the service speaks (negotiated via
	// the `Accept: application/vnd.pulumi+N` header).
	APIVersion *APIVersionCapabilityConfig

	// If non-nil, indicates that the service has advertised minimum CLI requirements
	// for `pulumi neo`.
	NeoCLIMode *NeoCLIModeConfig

	// Indicates whether the service supports the combined begin-update endpoint.
	BeginUpdate bool

	// Indicates whether the service supports reading a stack's outputs directly.
	StackOutputs bool

	// Indicates whether the service accepts the "awaiting" update status.
	AwaitingUpdateStatus bool

	// The version of stack update coherence windows the service supports, or 0 when it has none.
	CoherenceWindowsVersion int
}

// Parse decodes the CapabilitiesResponse into a Capabilities struct for ease of use.
func (r CapabilitiesResponse) Parse() (Capabilities, error) {
	var parsed Capabilities
	for _, entry := range r.Capabilities {
		switch entry.Capability {
		case cloudapitype.AppAPICapabilityDeltaCheckpointUploads:
			var upcfg DeltaCheckpointUploadsConfigV2
			if err := json.Unmarshal(entry.Configuration, &upcfg); err != nil {
				return Capabilities{}, fmt.Errorf("decoding DeltaCheckpointUploadsConfig returned %w", err)
			}
			parsed.DeltaCheckpointUpdates = &upcfg
		case cloudapitype.AppAPICapabilityDeltaCheckpointUploadsV2:
			if entry.Version == 2 {
				var upcfg DeltaCheckpointUploadsConfigV2
				if err := json.Unmarshal(entry.Configuration, &upcfg); err != nil {
					return Capabilities{}, fmt.Errorf("decoding DeltaCheckpointUploadsConfigV2 returned %w", err)
				}
				parsed.DeltaCheckpointUpdates = &upcfg
			}
		case cloudapitype.AppAPICapabilityBatchEncrypt:
			parsed.BatchEncryption = true
		case cloudapitype.AppAPICapabilityCopilotSummarizeError:
			if entry.Version == 1 {
				parsed.CopilotSummarizeErrorV1 = true
			}
		case cloudapitype.AppAPICapabilityCopilotExplainPreview:
			if entry.Version == 1 {
				parsed.CopilotExplainPreviewV1 = true
			}
		case cloudapitype.AppAPICapabilityDeploymentSchemaVersion:
			if entry.Version == 1 {
				var versionConfig DeploymentSchemaVersionConfig
				if err := json.Unmarshal(entry.Configuration, &versionConfig); err != nil {
					return Capabilities{}, fmt.Errorf("decoding DeploymentSchemaVersionConfig returned %w", err)
				}
				parsed.DeploymentSchemaVersion = versionConfig.Version
			}
		case cloudapitype.AppAPICapabilityStackPolicyPacks:
			if entry.Version == 1 {
				parsed.StackPolicyPacks = true
			}
		case cloudapitype.AppAPICapabilityAPIVersion:
			if entry.Version == 1 {
				var cfg APIVersionCapabilityConfig
				if err := json.Unmarshal(entry.Configuration, &cfg); err != nil {
					return Capabilities{}, fmt.Errorf("decoding APIVersionCapabilityConfig returned %w", err)
				}
				if err := cfg.validate(); err != nil {
					return Capabilities{}, fmt.Errorf("invalid APIVersionCapabilityConfig: %w", err)
				}
				parsed.APIVersion = &cfg
			}
		case cloudapitype.AppAPICapabilityNeoCLIMode:
			if entry.Version == 1 {
				var cfg NeoCLIModeConfig
				if err := json.Unmarshal(entry.Configuration, &cfg); err != nil {
					return Capabilities{}, fmt.Errorf("decoding NeoCLIModeConfig returned %w", err)
				}
				parsed.NeoCLIMode = &cfg
			}
		case cloudapitype.AppAPICapabilityBeginUpdate:
			if entry.Version == 1 {
				parsed.BeginUpdate = true
			}
		case cloudapitype.AppAPICapabilityStackOutputs:
			if entry.Version == 1 {
				parsed.StackOutputs = true
			}
		case cloudapitype.AppAPICapabilityUpdateStatusAwaiting:
			if entry.Version == 1 {
				parsed.AwaitingUpdateStatus = true
			}
		case cloudapitype.AppAPICapabilityCoherenceWindows:
			parsed.CoherenceWindowsVersion = entry.Version
		case cloudapitype.AppAPICapabilityEmailDelivery:
			// The CLI does not use this capability.
			continue
		default:
			continue
		}
	}
	return parsed, nil
}
