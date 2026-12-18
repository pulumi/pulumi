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

// Package cloudsetup contains shared types and utilities for cloud setup operations
package cloudsetup

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"
)

// DefaultProject is the ESC project an environment reference names when it omits one.
const DefaultProject = "default"

// OIDCClaims returns the audience and the `currentEnvironment.name` value used in the subject.
// For environments in the legacy default project, use an audience without prefix and environment name without project.
func OIDCClaims(audiencePrefix, orgName, escEnvironmentName string) (audience, subjectEnvName string) {
	if project, name, ok := strings.Cut(escEnvironmentName, "/"); ok && project == DefaultProject {
		return orgName, name
	}
	return audiencePrefix + ":" + orgName, escEnvironmentName
}

type SetupRequest struct {
	Provider string `json:"provider"`
}

// CloudSetupResult is the result of a cloud setup operation.
type CloudSetupResult struct {
	// Success indicates whether the setup operation succeeded.
	Success bool `json:"success" yaml:"success"`
	// Resources created or managed during setup.
	Resources []CloudSetupResource `json:"resources" yaml:"resources"`
	// Message is an optional message about the setup operation.
	Message string `json:"message,omitempty" yaml:"message,omitempty"`
}

// CloudSetupResource is a cloud resource that was created or managed during setup.
type CloudSetupResource struct {
	// Type of the resource.
	Type string `json:"type" yaml:"type"`
	// ID is the unique identifier of the resource.
	ID string `json:"id" yaml:"id"`
	// Name of the resource.
	Name string `json:"name" yaml:"name"`
	// Status of the resource operation.
	Status string `json:"status" yaml:"status"`
	// Error message if the resource operation failed.
	Error string `json:"error,omitempty" yaml:"error,omitempty"`
	// Properties holds additional properties of the resource.
	Properties map[string]string `json:"properties,omitempty" yaml:"properties,omitempty"`
}

// CloudAccount describes a cloud account, subscription, or project.
type CloudAccount struct {
	// ID of the account, subscription, or project.
	ID string `json:"id" yaml:"id"`
	// Name of the account, subscription, or project.
	Name string `json:"name" yaml:"name"`
	// Roles assumable within the account.
	Roles []string `json:"roles,omitempty" yaml:"roles,omitempty"`
	// Number is the project number (GCP only).
	Number int64 `json:"number,omitzero" yaml:"number,omitempty"`
}

// AzureEnvironmentInfo is the Azure environment configuration for a single subscription.
type AzureEnvironmentInfo struct {
	// SubscriptionID is the Azure subscription ID.
	SubscriptionID string `json:"subscriptionID" yaml:"subscriptionID"`
	// RoleID is the Azure role ID.
	RoleID string `json:"roleID" yaml:"roleID"`
	// ProjectName is the ESC project name.
	ProjectName string `json:"projectName" yaml:"projectName"`
	// EnvironmentName is the ESC environment name.
	EnvironmentName string `json:"environmentName" yaml:"environmentName"`
}

const (
	ResourceStatusCreated  = "created"
	ResourceStatusExisting = "existing"
	ResourceStatusUpdated  = "updated"
	ResourceStatusFailed   = "failed"
)

// ResourcePropertyWriteAccess is set to "true" on an access grant that already existed and allows
// writes, when setup was asked for read-only access.
const ResourcePropertyWriteAccess = "writeAccess"

// ReportExistingWriteAccess records the write grants that a reused identity held before a
// read-only setup. checkErr is the error from looking those grants up; it does not fail setup.
func (r *CloudSetupResult) ReportExistingWriteAccess(
	identity string, grants []CloudSetupResource, checkErr error,
) {
	if checkErr != nil {
		r.addMessage(fmt.Sprintf(
			"%s already existed, and checking it for write access failed, so it may have more than "+
				"read-only access: %v", identity, checkErr))
		return
	}
	if len(grants) == 0 {
		return
	}

	names := make([]string, 0, len(grants))
	for _, grant := range grants {
		grant.Status = ResourceStatusExisting
		grant.Properties = maps.Clone(grant.Properties)
		if grant.Properties == nil {
			grant.Properties = map[string]string{}
		}
		grant.Properties[ResourcePropertyWriteAccess] = "true"
		r.Resources = append(r.Resources, grant)
		names = append(names, grant.Name)
	}
	r.addMessage(fmt.Sprintf(
		"%s already existed and still has write access (%s). Setup added read-only access but did not "+
			"remove the existing access.", identity, strings.Join(names, ", ")))
}

func (r *CloudSetupResult) addMessage(message string) {
	if r.Message != "" {
		r.Message += " "
	}
	r.Message += message
}

// SetupError represents an error that occurred during cloud setup
type SetupError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Cause   error  `json:"-"`
}

func (e *SetupError) Error() string {
	if e.Cause != nil {
		return e.Message + ": " + e.Cause.Error()
	}
	return e.Message
}

func (e *SetupError) Unwrap() error {
	return e.Cause
}

const (
	//nolint:gosec // G101: constant name contains "CREDENTIALS", not a hardcoded credential value
	ErrorCodeInvalidCredentials = "INVALID_CREDENTIALS"
	ErrorCodeSetupFailed        = "SETUP_FAILED"
)

func NewSetupError(code, message string, cause error) *SetupError {
	return &SetupError{
		Code:    code,
		Message: message,
		Cause:   cause,
	}
}

func WrapSetupError(result *CloudSetupResult, resourceType string, err error) (*CloudSetupResult, error) {
	result.Resources = append(result.Resources, CloudSetupResource{
		Type:   resourceType,
		Status: ResourceStatusFailed,
		Error:  err.Error(),
	})
	message := "failed to create: " + resourceType

	return result, NewSetupError(ErrorCodeSetupFailed, message, err)
}

func RunWithRetries(ctx context.Context, maxAttempts int, sleepDuration time.Duration, operation func() error) error {
	var lastErr error
	for i := range maxAttempts {
		err := operation()
		if err == nil {
			return nil
		}
		lastErr = err

		if i < maxAttempts-1 {
			select {
			case <-ctx.Done():
				return errors.New("context cancelled while retrying operation")
			case <-time.After(sleepDuration):
			}
		}
	}

	return fmt.Errorf("operation failed after %d attempts, last error: %w", maxAttempts, lastErr)
}
