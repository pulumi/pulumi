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

package apitype

// OrgSubscription describes an organization's Pulumi Cloud subscription.
type OrgSubscription struct {
	// Product is the subscribed edition, e.g. "free" or "business-enterprise".
	Product string `json:"product"`
	// Status is the subscription status, e.g. "active" or "trialing".
	Status string `json:"status"`
	// TrialEnd is when the trial ends, in Unix seconds. Zero when not on a trial.
	TrialEnd int64 `json:"trialEnd,omitempty"`
}
