// Copyright 2023, Pulumi Corporation.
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

package client

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/esc"
)

const (
	DiagError   = "error"
	DiagWarning = "warning"
)

type EnvironmentDiagnostic = cloudapitype.EnvironmentDiagnostic

// DiagnosticRange returns the source range of the given diagnostic, or nil if it has none.
func DiagnosticRange(d EnvironmentDiagnostic) *esc.Range {
	if d.Range == nil {
		return nil
	}
	return &esc.Range{
		Environment: d.Range.Environment,
		Begin:       esc.Pos(d.Range.Begin),
		End:         esc.Pos(d.Range.End),
	}
}

func DiagnosticsHaveErrors(diags []EnvironmentDiagnostic) bool {
	for _, d := range diags {
		// Empty severity means error for backward compatibility.
		if d.Severity == DiagError || d.Severity == "" {
			return true
		}
	}
	return false
}

type EnvironmentErrorResponse struct {
	Code        int                     `json:"code,omitempty"`
	Message     string                  `json:"message,omitempty"`
	Diagnostics []EnvironmentDiagnostic `json:"diagnostics,omitempty"`
}

type RotateEnvironmentResponse struct {
	Code                int                     `json:"code,omitempty"`
	Message             string                  `json:"message,omitempty"`
	Diagnostics         []EnvironmentDiagnostic `json:"diagnostics,omitempty"`
	SecretRotationEvent SecretRotationEvent     `json:"secretRotationEvent,omitempty"`
}

type SecretRotationEvent struct {
	ID                   string              `json:"id"`
	EnvironmentID        string              `json:"environmentId"`
	CreatedAt            time.Time           `json:"created"`
	PreRotationRevision  int                 `json:"preRotationRevision"`
	PostRotationRevision *int                `json:"postRotationRevision,omitempty"`
	UserID               string              `json:"userID"`
	CompletedAt          *time.Time          `json:"completed,omitempty"`
	Status               RotationEventStatus `json:"status"`
	ScheduledActionID    *string             `json:"scheduledActionID,omitempty"`
	ErrorMessage         *string             `json:"errorMessage,omitempty"`
	Rotations            []SecretRotation    `json:"rotations"`
}

type SecretRotation struct {
	ID              string         `json:"id"`
	EnvironmentPath string         `json:"environmentPath"`
	Status          RotationStatus `json:"status"`
	ErrorMessage    *string        `json:"errorMessage,omitempty"`
}

type RotationEventStatus string

const (
	RotationEventSucceeded  RotationEventStatus = "succeeded"
	RotationEventFailed     RotationEventStatus = "failed"
	RotationEventInProgress RotationEventStatus = "in_progress"
)

type RotationStatus string

const (
	RotationSucceeded RotationStatus = "succeeded"
	RotationFailed    RotationStatus = "failed"
)

func (err EnvironmentErrorResponse) Error() string {
	errString := fmt.Sprintf("[%d] %s", err.Code, err.Message)
	if len(err.Diagnostics) > 0 {
		errString += "\nDiags: " + diagsErrorString(err.Diagnostics)
	}
	return errString
}

type EnvironmentDiagnosticError struct {
	Diagnostics []EnvironmentDiagnostic `json:"diagnostics,omitempty"`
}

// Error implements the Error interface.
func (err EnvironmentDiagnosticError) Error() string {
	return diagsErrorString(err.Diagnostics)
}

// DiagnosticLocation returns the "environment:line:column: " prefix of a diagnostic at the given position. A zero
// line means that only the environment is known.
func DiagnosticLocation(environment string, line, column int) string {
	if line == 0 {
		return environment + ": "
	}
	return fmt.Sprintf("%v:%v:%v: ", environment, line, column)
}

func diagsErrorString(envDiags []EnvironmentDiagnostic) string {
	var diags strings.Builder
	for _, d := range envDiags {
		if d.Range != nil {
			diags.WriteString(DiagnosticLocation(d.Range.Environment, d.Range.Begin.Line, d.Range.Begin.Column))
		}
		fmt.Fprintf(&diags, "%v\n", d.Summary)
		if d.Path != "" {
			fmt.Fprintf(&diags, "    at %v\n", d.Path)
		}
	}
	return diags.String()
}

type CloneEnvironmentRequest struct {
	Project                 string `json:"project,omitempty"`
	Name                    string `json:"name"`
	Version                 int    `json:"version,omitempty"`
	PreserveHistory         bool   `json:"preserveHistory,omitempty"`
	PreserveAccess          bool   `json:"preserveAccess,omitempty"`
	PreserveEnvironmentTags bool   `json:"preserveEnvironmentTags,omitempty"`
	PreserveRevisionTags    bool   `json:"preserveRevisionTags,omitempty"`
}

type EnvironmentRevisionRetracted struct {
	Replacement int       `json:"replacement"`
	At          time.Time `json:"at"`
	ByLogin     string    `json:"byLogin,omitempty"`
	ByName      string    `json:"byName,omitempty"`
	Reason      string    `json:"reason,omitempty"`
}

type EnvironmentRevision struct {
	Number       int       `json:"number"`
	Created      time.Time `json:"created"`
	CreatorLogin string    `json:"creatorLogin"`
	CreatorName  string    `json:"creatorName"`
	Tags         []string  `json:"tags"`

	Retracted *EnvironmentRevisionRetracted `json:"retracted,omitempty"`
}

type CreateEnvironmentRevisionTagRequest struct {
	Name     string `json:"name"`
	Revision *int   `json:"revision,omitempty"`
}

type UpdateEnvironmentRevisionTagRequest struct {
	Revision *int `json:"revision,omitempty"`
}

type CreateEnvironmentDraftResponse struct {
	ChangeRequestID      string `json:"changeRequestId"`
	LatestRevisionNumber int    `json:"latestRevisionNumber"`
}

type UpdateEnvironmentDraftResponse struct {
	ChangeRequestID      string `json:"changeRequestId"`
	LatestRevisionNumber int    `json:"latestRevisionNumber"`
}

type SubmitChangeRequestRequest struct {
	Description *string `json:"description,omitempty"`
}

type ChangeRequestUser struct {
	Name        string `json:"name"`
	GithubLogin string `json:"githubLogin"`
}

type ChangeRequestEntity struct {
	EntityType string `json:"entityType"`
	Project    string `json:"project,omitempty"`
	Name       string `json:"name,omitempty"`
}

type ChangeRequest struct {
	ID                   string              `json:"id"`
	Status               string              `json:"status"`
	Action               string              `json:"action"`
	Description          string              `json:"description"`
	CreatedAt            time.Time           `json:"createdAt"`
	CreatedBy            ChangeRequestUser   `json:"createdBy"`
	LatestRevisionNumber int                 `json:"latestRevisionNumber"`
	Entity               ChangeRequestEntity `json:"entity"`
}

type ListChangeRequestsResponse struct {
	ChangeRequests    []ChangeRequest `json:"changeRequests"`
	ContinuationToken string          `json:"continuationToken"`
}

type ChangeRequestEvent struct {
	ID                  string            `json:"id"`
	EventType           string            `json:"eventType"`
	ReplacedBy          string            `json:"replacedBy,omitempty"`
	RevisionNumber      int               `json:"revisionNumber"`
	CreatedAt           time.Time         `json:"createdAt"`
	CreatedBy           ChangeRequestUser `json:"createdBy"`
	Comment             string            `json:"comment,omitempty"`
	PreviousStatus      string            `json:"previousStatus,omitempty"`
	NewStatus           string            `json:"newStatus,omitempty"`
	Reason              string            `json:"reason,omitempty"`
	PreviousDescription string            `json:"previousDescription,omitempty"`
	NewDescription      string            `json:"newDescription,omitempty"`
}

type ListChangeRequestEventsResponse struct {
	Events            []ChangeRequestEvent `json:"events"`
	ContinuationToken string               `json:"continuationToken"`
}

type ChangeGateRuleEvaluation struct {
	RuleType          string              `json:"ruleType"`
	RequiredApprovals int                 `json:"requiredApprovals,omitempty"`
	Approvers         []ChangeRequestUser `json:"approvers,omitempty"`
}

type ChangeGateEvaluation struct {
	ID          string                   `json:"id"`
	Name        string                   `json:"name"`
	Satisfied   bool                     `json:"satisfied"`
	RuleDetails ChangeGateRuleEvaluation `json:"ruleDetails"`
}

type ChangeRequestGateEvaluation struct {
	Satisfied       bool                   `json:"satisfied"`
	ApplicableGates []ChangeGateEvaluation `json:"applicableGates"`
}

type GetChangeRequestResponse struct {
	ChangeRequest
	GateEvaluation ChangeRequestGateEvaluation `json:"gateEvaluation"`
}

type ChangeRequestComment struct {
	Comment string `json:"comment,omitempty"`
}

type ApproveChangeRequestRequest struct {
	RevisionNumber int    `json:"revisionNumber"`
	Comment        string `json:"comment,omitempty"`
}

type ChangeRequestApplyResult struct {
	EntityURL string `json:"entityUrl"`
	Message   string `json:"message,omitempty"`
}

type EnvironmentDraftStatus struct {
	BaseRevision        int `json:"baseRevision"`
	EnvironmentRevision int `json:"environmentRevision"`
	DraftRevisionNumber int `json:"draftRevisionNumber"`
}

// EnvironmentDraftConflict holds 1-based line ranges [start, end) in the revision the draft is based on,
// the environment's current revision, and the draft. An empty range has end equal to start.
type EnvironmentDraftConflict struct {
	StartLine      int `json:"startLine"`
	EndLine        int `json:"endLine"`
	HeadStartLine  int `json:"headStartLine"`
	HeadEndLine    int `json:"headEndLine"`
	DraftStartLine int `json:"draftStartLine"`
	DraftEndLine   int `json:"draftEndLine"`
}

type EnvironmentDraftRebaseResponse struct {
	ChangeRequestID     string                     `json:"changeRequestId"`
	DraftRevisionNumber int                        `json:"draftRevisionNumber"`
	Conflicts           []EnvironmentDraftConflict `json:"conflicts"`
}

type EnvironmentTag struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Value       string    `json:"value"`
	Created     time.Time `json:"created"`
	Modified    time.Time `json:"modified"`
	EditorLogin string    `json:"editorLogin"`
	EditorName  string    `json:"editorName"`
}

type ListEnvironmentTagsResponse struct {
	Tags      map[string]*EnvironmentTag `json:"tags"`
	NextToken string                     `json:"nextToken"`
}

type TagRequest struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type CreateEnvironmentTagRequest = TagRequest

type UpdateEnvironmentTagRequest struct {
	CurrentTag TagRequest `json:"currentTag"`
	NewTag     TagRequest `json:"newTag"`
}

type EnvironmentRevisionTag struct {
	Name        string    `json:"name"`
	Revision    int       `json:"revision"`
	Created     time.Time `json:"created"`
	Modified    time.Time `json:"modified"`
	EditorLogin string    `json:"editorLogin"`
	EditorName  string    `json:"editorName"`
}

type ListEnvironmentRevisionTagsResponse struct {
	Tags      []EnvironmentRevisionTag `json:"tags"`
	NextToken string                   `json:"nextToken"`
}
type OrgEnvironment struct {
	Organization string `json:"organization,omitempty"`
	Project      string `json:"project,omitempty"`
	Name         string `json:"name,omitempty"`
}

type ListEnvironmentsResponse struct {
	Environments []OrgEnvironment `json:"environments,omitempty"`
	NextToken    string           `json:"nextToken,omitempty"`
}

type UpdateEnvironmentResponse struct {
	EnvironmentDiagnosticError
}

type CheckEnvironmentResponse struct {
	Diagnostics []EnvironmentDiagnostic `json:"diagnostics,omitempty"`
}

type OpenEnvironmentResponse struct {
	ID          string                  `json:"id"`
	Diagnostics []EnvironmentDiagnostic `json:"diagnostics,omitempty"`
}

type CreateEnvironmentOpenRequestResponse struct {
	ChangeRequests []EnvironmentOpenRequestChangeRequest `json:"changeRequests"`
}

type EnvironmentOpenRequestChangeRequest struct {
	ProjectName          string `json:"projectName"`
	EnvironmentName      string `json:"environmentName"`
	ChangeRequestID      string `json:"changeRequestId"`
	LatestRevisionNumber int    `json:"latestRevisionNumber"`
	ETag                 string `json:"etag"`
}

type EnvironmentOpenRequest struct {
	GrantExpirationSeconds int `json:"grantExpirationSeconds"`
	AccessDurationSeconds  int `json:"accessDurationSeconds"`
}

type RetractEnvironmentRevisionRequest struct {
	Replacement *int   `json:"replacement,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

// GetDefaultOrganizationResponse returns the backend's opinion of which organization
// to default to for a given user, if a default organization has not been configured.
type GetDefaultOrganizationResponse struct {
	// Returns the organization name.
	// Can be an empty string, if the user is a member of no organizations
	Organization string `json:"gitHubLogin"`
}

type EnvironmentMetadata struct {
	ID           string   `json:"id"`
	GatedActions []string `json:"gatedActions,omitempty"`
	// ActiveChangeRequest is the caller's open draft, which blocks them from creating another.
	ActiveChangeRequest *ChangeRequestRef `json:"activeChangeRequest,omitempty"`
}

type ChangeRequestRef struct {
	ChangeRequestID string `json:"changeRequestId"`
}

type EnvironmentSettings struct {
	DeletionProtected bool `json:"deletionProtected"`
}

type PatchEnvironmentSettingsRequest struct {
	DeletionProtected *bool `json:"deletionProtected,omitempty"`
}

// EnvironmentWebhook describes a webhook attached to an environment.
type EnvironmentWebhook struct {
	Active           bool     `json:"active"`
	DisplayName      string   `json:"displayName"`
	Name             string   `json:"name"`
	OrganizationName string   `json:"organizationName"`
	PayloadURL       string   `json:"payloadUrl"`
	EnvName          string   `json:"envName,omitempty"`
	Filters          []string `json:"filters,omitempty"`
	Format           string   `json:"format,omitempty"`
	Groups           []string `json:"groups,omitempty"`
	ProjectName      string   `json:"projectName,omitempty"`
	Secret           string   `json:"secret,omitempty"`
	StackName        string   `json:"stackName,omitempty"`
	HasSecret        bool     `json:"hasSecret,omitempty"`
	SecretCiphertext string   `json:"secretCiphertext,omitempty"`
}

// CreateEnvironmentWebhookRequest is the request body for creating a webhook on an environment.
// OrganizationName, ProjectName, and EnvName must match the URL path or the service returns 400.
type CreateEnvironmentWebhookRequest struct {
	Active           bool     `json:"active"`
	DisplayName      string   `json:"displayName"`
	Name             string   `json:"name"`
	OrganizationName string   `json:"organizationName"`
	ProjectName      string   `json:"projectName,omitempty"`
	EnvName          string   `json:"envName,omitempty"`
	PayloadURL       string   `json:"payloadUrl"`
	Filters          []string `json:"filters,omitempty"`
	Groups           []string `json:"groups,omitempty"`
	Format           string   `json:"format,omitempty"`
	Secret           string   `json:"secret,omitempty"`
}

// UpdateEnvironmentWebhookRequest is the PATCH body for updating an environment webhook. The
// service's PATCH handler unconditionally replaces DisplayName, PayloadURL, Active, Filters,
// and Groups from the body, so callers must send the full desired state. Format and Secret are
// the only fields with "leave unchanged" semantics (nil pointer / empty string respectively),
// and Secret accepts the sentinel "__remove-secret" to clear a stored secret.
type UpdateEnvironmentWebhookRequest struct {
	Active      bool     `json:"active"`
	DisplayName string   `json:"displayName"`
	PayloadURL  string   `json:"payloadUrl"`
	Filters     []string `json:"filters,omitempty"`
	Groups      []string `json:"groups,omitempty"`
	Format      *string  `json:"format,omitempty"`
	Secret      string   `json:"secret,omitempty"`
}

// EnvironmentWebhookDelivery describes a single webhook delivery attempt.
type EnvironmentWebhookDelivery struct {
	ID              string `json:"id"`
	Kind            string `json:"kind"`
	Timestamp       int64  `json:"timestamp"`
	Duration        int64  `json:"duration"`
	Payload         string `json:"payload"`
	RequestURL      string `json:"requestUrl"`
	RequestHeaders  string `json:"requestHeaders"`
	ResponseCode    int64  `json:"responseCode"`
	ResponseHeaders string `json:"responseHeaders"`
	ResponseBody    string `json:"responseBody"`
}

// ScheduledAction describes a scheduled action attached to an environment.
//
// Time fields (Created, Modified, LastExecuted, NextExecution, ScheduleOnce) are kept as
// raw ISO 8601 strings on the wire; callers can parse them as needed.
type ScheduledAction struct {
	ID            string          `json:"id"`
	OrgID         string          `json:"orgID"`
	Kind          string          `json:"kind"`
	Paused        bool            `json:"paused"`
	Created       string          `json:"created"`
	Modified      string          `json:"modified"`
	LastExecuted  string          `json:"lastExecuted"`
	NextExecution string          `json:"nextExecution"`
	Definition    json.RawMessage `json:"definition,omitempty"`
	ScheduleCron  string          `json:"scheduleCron,omitempty"`
	ScheduleOnce  string          `json:"scheduleOnce,omitempty"`
}

// ListScheduledActionsResponse is the response shape for listing an environment's schedules.
type ListScheduledActionsResponse struct {
	Schedules []ScheduledAction `json:"schedules"`
}

// CreateEnvironmentScheduleRequest is the request body for creating a scheduled action on an
// environment. Exactly one of ScheduleCron or ScheduleOnce should be set.
type CreateEnvironmentScheduleRequest struct {
	ScheduleCron          string                                          `json:"scheduleCron,omitempty"`
	ScheduleOnce          string                                          `json:"scheduleOnce,omitempty"`
	SecretRotationRequest *CreateEnvironmentSecretRotationScheduleRequest `json:"secretRotationRequest,omitempty"`
}

// CreateEnvironmentSecretRotationScheduleRequest is the secret-rotation-specific payload for
// CreateEnvironmentScheduleRequest. An empty EnvironmentPath means rotate the whole environment.
type CreateEnvironmentSecretRotationScheduleRequest struct {
	EnvironmentPath string `json:"environmentPath"`
}

// UpdateEnvironmentScheduleRequest is the PATCH body for an existing scheduled action. Only the
// fields set on the request are modified.
type UpdateEnvironmentScheduleRequest struct {
	ScheduleCron          string                                          `json:"scheduleCron,omitempty"`
	ScheduleOnce          string                                          `json:"scheduleOnce,omitempty"`
	SecretRotationRequest *CreateEnvironmentSecretRotationScheduleRequest `json:"secretRotationRequest,omitempty"`
}

// ScheduleHistoryEvent describes a single execution of a scheduled action.
type ScheduleHistoryEvent struct {
	ID                string `json:"id"`
	ScheduledActionID string `json:"scheduledActionID"`
	Executed          string `json:"executed"`
	Version           int    `json:"version"`
	Result            string `json:"result"`
}

// ListScheduleHistoryResponse is the response shape for listing a schedule's execution history.
type ListScheduleHistoryResponse struct {
	ScheduleHistoryEvents []ScheduleHistoryEvent `json:"scheduleHistoryEvents"`
}

// EnvironmentImportReferrer represents an `import` reference from another environment.
type EnvironmentImportReferrer struct {
	Project  string `json:"project"`
	Name     string `json:"name"`
	Revision int64  `json:"revision"`
}

// EnvironmentStackReferrer represents a reference from an IaC stack.
type EnvironmentStackReferrer struct {
	Project string `json:"project"`
	Stack   string `json:"stack"`
	Version int64  `json:"version"`
}

// EnvironmentInsightsAccountReferrer represents a reference from an Insights account.
type EnvironmentInsightsAccountReferrer struct {
	AccountName string `json:"accountName"`
}

// EnvironmentReferrer represents an entity that refers to an environment. Exactly one of the
// pointer fields will be non-nil, indicating which kind of referrer this is.
type EnvironmentReferrer struct {
	Environment     *EnvironmentImportReferrer          `json:"environment,omitempty"`
	Stack           *EnvironmentStackReferrer           `json:"stack,omitempty"`
	InsightsAccount *EnvironmentInsightsAccountReferrer `json:"insightsAccount,omitempty"`
}

// ListEnvironmentReferrersResponse contains a list of entities that reference an environment,
// keyed by the revision tag of the referenced environment (e.g. "latest" or "3").
type ListEnvironmentReferrersResponse struct {
	Referrers         map[string][]EnvironmentReferrer `json:"referrers"`
	ContinuationToken string                           `json:"continuationToken,omitempty"`
}
