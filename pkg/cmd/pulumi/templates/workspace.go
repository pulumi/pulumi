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

package templates

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

type getProjectTemplateFunc = func(ctx context.Context, templateNamePathOrURL string, cwd string, offline bool,
	templateKind TemplateKind,
) (TemplateRepository, error)

func (f *fetch) listProjectTemplates(
	ctx context.Context, templateNamePathOrURL string, cwd string, scope SearchScope,
	templateKind TemplateKind, get getProjectTemplateFunc, c *cleanup,
) {
	repo, err := get(ctx, templateNamePathOrURL, cwd, scope == ScopeLocal, templateKind)
	if err != nil {
		if notFound, ok := errors.AsType[TemplateNotFoundError](err); ok {
			f.addErrorOnEmpty(notFound)
			return
		}
		// Bail on all errors unless its a 401 from a Pulumi Cloud backend...
		if !errors.Is(err, ErrPulumiCloudUnauthorized) {
			f.addError(err)
			return
		}

		// ...If the request has 401'd AND we've identified the backend as being a Pulumi Cloud instance, we can
		// attempt to retrieve the template using the user's Pulumi Cloud credentials.
		repo, err = retrievePrivatePulumiCloudTemplate(templateNamePathOrURL)
		if err != nil {
			f.addError(err)
			return
		}
	}
	c.add(repo.Delete)
	projectTemplates, err := repo.Templates()
	if err != nil {
		f.addError(fmt.Errorf("could not get template from workspace: %w", err))
		return
	}

	f.addDownloadedTemplates(projectTemplates)
}

// Retrieve a Private template from the given Pulumi Cloud URL **including an auth token for Pulumi Cloud**.
func retrievePrivatePulumiCloudTemplate(templateURL string) (TemplateRepository, error) {
	u, err := url.Parse(templateURL)
	if err != nil {
		return TemplateRepository{}, fmt.Errorf("parsing template URL: %w", err)
	}
	// The account is looked up under https://<host> below, but the retry is sent to templateURL
	// exactly as given, so a plaintext URL puts the account's bearer token on the wire. Loopback
	// is exempt because that traffic never reaches the network.
	if u.Scheme != "https" && !isLoopbackHost(u.Hostname()) {
		return TemplateRepository{}, fmt.Errorf(
			"refusing to send Pulumi Cloud credentials to %s over %q: private templates require https",
			u.Host, u.Scheme,
		)
	}
	// Docs convention is to store the cloud URL with the protocol.
	// e.g. `pulumi login https://api.pulumi.com` or `pulumi login https://api.acme.org`
	templatePulumiCloudHost := "https://" + u.Host

	account, _, err := workspace.GetAccountWithAgentFallback(templatePulumiCloudHost)
	if err != nil {
		return TemplateRepository{}, fmt.Errorf(
			"looking up pulumi cloud backend %s: %w",
			templatePulumiCloudHost,
			err,
		)
	}

	if account.AccessToken == "" {
		return TemplateRepository{}, fmt.Errorf("no access token found for %s", templatePulumiCloudHost)
	}

	templateRepository, err := RetrieveZIPTemplates(templateURL, func(req *http.Request) {
		req.Header.Set("Authorization", "token "+account.AccessToken)
	})

	if errors.Is(err, ErrPulumiCloudUnauthorized) {
		return TemplateRepository{}, fmt.Errorf(
			"unauthorized to access template at %s. You may not have access to this template or token may have expired",
			templatePulumiCloudHost,
		)
	}

	// Caller can handle other errors
	return templateRepository, err
}

// isLoopbackHost reports whether host names the local machine.
func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.IsLoopback()
}

func (f *fetch) addDownloadedTemplates(src []ProjectTemplate) {
	for _, t := range src {
		f.addTemplate(projectTemplate{t})
	}
}

var _ Template = projectTemplate{}

type projectTemplate struct {
	t ProjectTemplate
}

func (t projectTemplate) Name() string        { return t.t.Name }
func (t projectTemplate) DisplayName() string { return t.t.Name }
func (t projectTemplate) Description() string { return t.t.Description }
func (t projectTemplate) Error() error        { return t.t.Error }
func (t projectTemplate) Publisher() string   { return "" }
func (t projectTemplate) Download(ctx context.Context) (ProjectTemplate, error) {
	return t.t, nil
}
