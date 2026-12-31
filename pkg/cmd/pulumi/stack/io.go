// Copyright 2024, Pulumi Corporation.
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

package stack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"

	survey "github.com/AlecAivazis/survey/v2"
	surveycore "github.com/AlecAivazis/survey/v2/core"

	"github.com/pulumi/pulumi/pkg/v3/backend"
	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	"github.com/pulumi/pulumi/pkg/v3/backend/state"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/stack"
	"github.com/pulumi/pulumi/pkg/v3/secrets"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/slice"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/version"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

func LoadProjectStack(
	ctx context.Context,
	sink diag.Sink,
	project *workspace.Project,
	stack backend.Stack,
	configFile string,
) (*workspace.ProjectStack, error) {
	if configFile != "" {
		return workspace.LoadProjectStack(sink, project, configFile)
	}
	project, configFilePath, err := workspace.DetectProjectStackPath(stack.Ref().Name().Q())
	if err != nil {
		return nil, fmt.Errorf("could not detect project stack path: %w", err)
	}
	if stack.ConfigLocation().IsRemote {
		// Check if the config file also exists and warn if it does.
		_, err = os.Stat(configFilePath)
		if err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("checking if config file %s exists: %v", configFilePath, err)
		}
		if err == nil {
			sink.Warningf(
				diag.Message("", "config file %s exists but will be ignored because this stack uses remote config"),
				configFilePath,
			)
		}
		return stack.LoadRemoteConfig(ctx, project)
	}
	return workspace.LoadProjectStack(sink, project, configFilePath)
}

func SaveProjectStack(
	ctx context.Context, stack backend.Stack, ps *workspace.ProjectStack, configFile string,
) error {
	if configFile != "" {
		return ps.Save(configFile)
	}
	if stack.ConfigLocation().IsRemote {
		return stack.SaveRemoteConfig(ctx, ps)
	}
	return pkgWorkspace.SaveProjectStack(stack.Ref().Name().Q(), ps)
}

type LoadOption int

const (
	// LoadOnly specifies that we should stop after loading the stack.
	LoadOnly LoadOption = 1 << iota

	// OfferNew is set if we want to allow the user
	// to create a stack if one was not found.
	OfferNew

	// SetCurrent is set if we want to change the current stack
	// once one is found or created.
	SetCurrent
)

// OfferNew reports whether the stackOfferNew flag is set.
func (o LoadOption) OfferNew() bool {
	return o&OfferNew != 0
}

// SetCurrent reports whether the stackSetCurrent flag is set.
func (o LoadOption) SetCurrent() bool {
	return o&SetCurrent != 0
}

// RequireStack will require that a stack exists.  If stackName is blank, the currently selected stack from
// the workspace is returned.  If no stack with either the given name, or a currently selected stack, exists,
// and we are in an interactive terminal, the user will be prompted to create a new stack.
func RequireStack(ctx context.Context, sink diag.Sink, ws pkgWorkspace.Context, lm cmdBackend.LoginManager,
	stackName string, lopt LoadOption, opts display.Options, configFile string,
) (backend.Stack, error) {
	if stackName == "" {
		return requireCurrentStack(ctx, sink, ws, lm, lopt, opts, configFile)
	}

	// Try to read the current project
	project, root, err := ws.ReadProject("")
	if err != nil && !errors.Is(err, workspace.ErrProjectNotFound) {
		return nil, err
	}

	b, err := cmdBackend.CurrentBackend(ctx, ws, lm, project, opts)
	if err != nil {
		return nil, err
	}

	stackRef, err := b.ParseStackReference(stackName)
	if err != nil {
		return nil, err
	}

	stack, err := b.GetStack(ctx, stackRef)
	if err != nil {
		return nil, err
	}
	if stack != nil {
		return stack, nil
	}

	// No stack was found.  If we're in a terminal, prompt to create one.
	// Writes go to the process streams: this helper is shared across many
	// commands and is only reached in interactive terminal sessions.
	if lopt.OfferNew() && cmdutil.Interactive() {
		fmt.Printf("The stack '%s' does not exist.\n", stackName) //nolint:forbidigo
		fmt.Printf("\n")                                          //nolint:forbidigo
		_, err = cmdutil.ReadConsole("If you would like to create this stack now, please press <ENTER>, otherwise " +
			"press ^C")
		if err != nil {
			return nil, err
		}

		return CreateStack(ctx, sink, ws, b, stackRef, root, CreateStackOptions{
			SetCurrent: lopt.SetCurrent(), ConfigFile: configFile,
		})
	}

	return nil, backenderr.StackNotFoundError{StackName: stackName}
}

func requireCurrentStack(
	ctx context.Context, sink diag.Sink, ws pkgWorkspace.Context,
	lm cmdBackend.LoginManager, lopt LoadOption, opts display.Options, configFile string,
) (backend.Stack, error) {
	// Try to read the current project
	project, _, err := ws.ReadProject("")
	if err != nil && !errors.Is(err, workspace.ErrProjectNotFound) {
		return nil, err
	}

	// Search for the current stack.
	b, err := cmdBackend.CurrentBackend(ctx, ws, lm, project, opts)
	if err != nil {
		return nil, err
	}
	stack, err := state.CurrentStack(ctx, ws, b)
	if err != nil {
		return nil, err
	} else if stack != nil {
		return stack, nil
	}

	// If no current stack exists, and we are interactive, prompt to select or create one.
	return ChooseStack(ctx, sink, ws, b, lopt, opts, configFile)
}

// ChooseStack will prompt the user to choose amongst the full set of stacks in the given backend.  If offerNew is
// true, then the option to create an entirely new stack is provided and will create one as desired.
func ChooseStack(ctx context.Context, sink diag.Sink, ws pkgWorkspace.Context,
	b backend.Backend, lopt LoadOption, opts display.Options, configFile string,
) (backend.Stack, error) {
	lopt ^= SetCurrent
	// Prepare our error in case we need to issue it.  Bail early if we're not interactive.
	var chooseStackErr string
	if lopt.OfferNew() {
		chooseStackErr = "no stack selected; please use `pulumi stack select` or `pulumi stack init` to choose one"
	} else {
		chooseStackErr = "no stack selected; please use `pulumi stack select` to choose one"
	}
	if !cmdutil.Interactive() {
		return nil, errors.New(chooseStackErr)
	}

	proj, root, err := ws.ReadProject("")
	if err != nil {
		return nil, err
	}

	// List stacks as available options.
	project := string(proj.Name)

	var (
		allStackRefs []backend.StackReference
		inContToken  backend.ContinuationToken
	)
	for {
		stackRefs, outContToken, err := b.ListStackNames(ctx, backend.ListStackNamesFilter{Project: &project}, inContToken)
		if err != nil {
			return nil, fmt.Errorf("could not query backend for stacks: %w", err)
		}

		allStackRefs = append(allStackRefs, stackRefs...)

		if outContToken == nil {
			break
		}
		inContToken = outContToken
	}

	options := slice.Prealloc[string](len(allStackRefs))
	for _, stackRef := range allStackRefs {
		name := stackRef.String()
		options = append(options, name)
	}
	sort.Strings(options)

	// If a stack is already selected, make that the default.
	var defaultOption string
	currStack, currErr := state.CurrentStack(ctx, ws, b)
	contract.IgnoreError(currErr)
	if currStack != nil {
		defaultOption = currStack.Ref().String()
	}

	// If we are offering to create a new stack, add that to the end of the list.
	// Otherwise, default to a stack if one exists – otherwise pressing enter will result in
	// the empty string being passed (see https://github.com/go-survey/survey/issues/342).
	const newOption = "<create a new stack>"
	if lopt.OfferNew() {
		options = append(options, newOption)
		// If we're offering the option to make a new stack AND we don't have a default current stack then
		// make the new option the default
		if defaultOption == "" {
			defaultOption = newOption
		}
	} else if len(options) == 0 {
		// If no options are available, we can't offer a choice!
		return nil, backenderr.NoStacksError{}
	} else if defaultOption == "" {
		defaultOption = options[0]
	}

	// Customize the prompt a little bit (and disable color since it doesn't match our scheme).
	surveycore.DisableColor = true
	message := "\rPlease choose a stack"
	if lopt.OfferNew() {
		message += ", or create a new one:"
	} else {
		message += ":"
	}
	message = opts.Color.Colorize(colors.SpecPrompt + message + colors.Reset)

	var option string
	if err = ui.AskOne(&survey.Select{
		Message: message,
		Options: options,
		Default: defaultOption,
	}, &option, ui.SurveyIcons(opts.Color)); err != nil {
		return nil, errors.New(chooseStackErr)
	}

	if option == newOption {
		hint := "Please enter your desired stack name"
		if b.SupportsOrganizations() {
			hint += ".\nTo create a stack in an organization, " +
				"use the format <org-name>/<stack-name> (e.g. `acmecorp/dev`)"
		}
		stackName, readErr := cmdutil.ReadConsole(hint)
		if readErr != nil {
			return nil, readErr
		}

		stackRef, parseErr := b.ParseStackReference(stackName)
		if parseErr != nil {
			return nil, parseErr
		}

		return CreateStack(ctx, sink, ws, b, stackRef, root, CreateStackOptions{
			SetCurrent: lopt.SetCurrent(), ConfigFile: configFile,
		})
	}

	// With the stack name selected, look it up from the backend.
	stackRef, err := b.ParseStackReference(option)
	if err != nil {
		return nil, fmt.Errorf("parsing selected stack: %w", err)
	}
	// GetStack may return (nil, nil) if the stack isn't found.
	stack, err := b.GetStack(ctx, stackRef)
	if err != nil {
		return nil, fmt.Errorf("getting selected stack: %w", err)
	}
	if stack == nil {
		return nil, backenderr.StackNotFoundError{StackName: stackRef.String()}
	}

	// If setCurrent is true, we'll persist this choice so it'll be used for future CLI operations.
	if lopt.SetCurrent() {
		if err = state.SetCurrentStack(ws, state.BackendURLKey(b), stackRef.FullyQualifiedName().String()); err != nil {
			return nil, err
		}
	}

	return stack, nil
}

// CreateStackOptions are the options for creating a stack from the CLI.
type CreateStackOptions struct {
	// Teams to grant access to the new stack.
	Teams []string
	// SetCurrent selects the new stack as the current one.
	SetCurrent bool
	// SecretsProvider names the secrets provider to configure the stack with.
	SecretsProvider string
	// UseRemoteConfig stores the stack's configuration in an ESC environment.
	UseRemoteConfig bool
	// ConfigFile overrides the path the stack's configuration is read from and written to.
	ConfigFile string
	// ManagedEnvironment creates an ESC environment that the stack manages, defined in the stack's YAML config file.
	ManagedEnvironment bool
	// Quiet suppresses the "Created stack" announcement so the caller can own the creation summary.
	Quiet bool
	// Secrets is a secrets manager prepared with PrepareNewStackSecrets, used unless the stack's config file
	// already has secrets settings of its own.
	Secrets *NewStackSecrets
}

// NewStackSecrets is a secrets manager prepared for a stack before it is created, with the stack config
// settings that record it.
type NewStackSecrets struct {
	settings *workspace.ProjectStack
	sm       secrets.Manager
}

// PrepareNewStackSecrets creates the secrets manager for a new stack, as CreateStack would for a stack
// with no config file, so that a caller can ask for its passphrase before writing anything.
func PrepareNewStackSecrets(
	ctx context.Context, b backend.Backend, secretsProvider string,
) (*NewStackSecrets, error) {
	settings := &workspace.ProjectStack{}
	_, sm, err := createSecretsManagerForNewStack(ctx, b, settings, secretsProvider)
	if err != nil {
		return nil, fmt.Errorf("could not create secrets manager for new stack: %w", err)
	}
	return &NewStackSecrets{settings: settings, sm: sm}, nil
}

// newStackSecretsManager creates the secrets manager for a new stack whose config is ps, recording its
// settings in ps, or uses prepared when ps has no secrets settings of its own. It reports whether ps changed.
func newStackSecretsManager(
	ctx context.Context, b backend.Backend, ps *workspace.ProjectStack, secretsProvider string,
	prepared *NewStackSecrets,
) (bool, secrets.Manager, error) {
	if prepared == nil || hasSecretsSettings(ps) {
		return createSecretsManagerForNewStack(ctx, b, ps, secretsProvider)
	}
	ps.SecretsProvider = prepared.settings.SecretsProvider
	ps.EncryptionSalt = prepared.settings.EncryptionSalt
	ps.EncryptedKey = prepared.settings.EncryptedKey
	return hasSecretsSettings(ps), prepared.sm, nil
}

func hasSecretsSettings(ps *workspace.ProjectStack) bool {
	return ps.SecretsProvider != "" || ps.EncryptionSalt != "" || ps.EncryptedKey != ""
}

// InitStack creates the stack.
func InitStack(
	ctx context.Context, sink diag.Sink, ws pkgWorkspace.Context, b backend.Backend, stackName string,
	root string, opts CreateStackOptions,
) (backend.Stack, error) {
	stackRef, err := b.ParseStackReference(stackName)
	if err != nil {
		return nil, err
	}
	return CreateStack(ctx, sink, ws, b, stackRef, root, opts)
}

// ErrSaveStackConfig wraps `SaveProjectStack` errors that occur in `CreateStack` after the
// backend stack has already been successfully created. Callers can detect this case via
// `errors.Is(err, ErrSaveStackConfig)` to know that the backend stack exists despite the error
// (e.g. so they can clean it up).
var ErrSaveStackConfig = errors.New("saving stack config")

// ErrCreatedWithoutManagedEnvironment is returned by `CreateStack` when the backend created the stack but did not
// create the ESC environment it was asked for, so the stack exists despite the error.
var ErrCreatedWithoutManagedEnvironment = errors.New("the stack was created without an ESC environment")

// ErrSelectCreatedStack is returned by `CreateStack` when it created the stack but could not select it as the current
// stack, so the stack exists despite the error.
var ErrSelectCreatedStack = errors.New("selecting the new stack")

// StackCreatedDespiteError reports whether err is a `CreateStack` error returned after the backend created the stack.
func StackCreatedDespiteError(err error) bool {
	return errors.Is(err, ErrSaveStackConfig) ||
		errors.Is(err, ErrSelectCreatedStack) ||
		errors.Is(err, ErrCreatedWithoutManagedEnvironment)
}

// CreateStack creates a stack with the given name, and optionally selects it as the current.
func CreateStack(ctx context.Context, sink diag.Sink, ws pkgWorkspace.Context,
	b backend.Backend, stackRef backend.StackReference, root string, opts CreateStackOptions,
) (backend.Stack, error) {
	var managedStackFile string
	if opts.ManagedEnvironment {
		if _, err := backend.AsManagedEnvironmentsBackend(b); err != nil {
			return nil, err
		}
		path, err := managedStackFilePath(stackRef.Name().Q(), opts.ConfigFile)
		if err != nil {
			return nil, err
		}
		managedStackFile = path
	}

	ps, err := readStackConfiguration(ctx, sink, ws, b, stackRef, opts.ConfigFile)
	if err != nil {
		return nil, fmt.Errorf("could not read stack configuration for new stack: %w", err)
	}
	if opts.ManagedEnvironment && (len(ps.Config) > 0 || ps.Environment != nil) {
		return nil, fmt.Errorf("%s already has config or an environment; delete its `config` and `environment` "+
			"sections, or the file, before creating a managed stack", managedStackFile)
	}
	// preview and up would load a stack secrets manager from these keys and ask for its passphrase or key.
	if opts.ManagedEnvironment && hasSecretsSettings(ps) {
		return nil, fmt.Errorf("%s already has secrets provider settings; delete its `secretsprovider`, "+
			"`encryptionsalt` and `encryptedkey` keys, or the file, before creating a managed stack", managedStackFile)
	}
	needsSave, sm, err := newStackSecretsManager(ctx, b, ps, opts.SecretsProvider, opts.Secrets)
	if err != nil {
		return nil, fmt.Errorf("could not create secrets manager for new stack: %w", err)
	}

	// If we have a non-empty secrets manager, we'll send it off to the backend as part of the initial state to be stored
	// for the stack.
	var initialState *apitype.UntypedDeployment
	if sm != nil {
		// Leave Time unset. This checkpoint only persists the secrets provider, so it is
		// not an update. A manifest time is what `pulumi stack` reports as "last updated".
		m := deploy.Manifest{
			Version: version.Version,
			Plugins: nil,
		}
		m.Magic = m.NewMagic()

		d := &apitype.DeploymentV3{
			Manifest: m.Serialize(),
			SecretsProviders: &apitype.SecretsProvidersV1{
				Type:  sm.Type(),
				State: sm.State(),
			},
		}
		dJSON, err := json.Marshal(d)
		if err != nil {
			return nil, fmt.Errorf("could not serialize initial state for new stack: %w", err)
		}

		initialState = &apitype.UntypedDeployment{
			Version:    3,
			Deployment: dJSON,
		}
	}

	backendOpts := backend.CreateStackOptions{
		Teams:              opts.Teams,
		ManagedEnvironment: opts.ManagedEnvironment,
	}

	var escEnvironment string
	if opts.UseRemoteConfig {
		proj, found := stackRef.Project()
		if !found {
			return nil, errors.New("could not get project from stack reference")
		}
		escEnvironment = proj.String() + "/" + stackRef.Name().String()
		backendOpts.Config = &apitype.StackConfig{
			Environment: escEnvironment,
		}
	}

	stack, err := b.CreateStack(ctx, stackRef, root, initialState, &backendOpts)
	if err != nil {
		// If it's a well-known error, don't wrap it.
		if _, ok := err.(*backenderr.StackAlreadyExistsError); ok {
			return nil, err
		}
		if _, ok := err.(*backenderr.OverStackLimitError); ok {
			return nil, err
		}
		return nil, fmt.Errorf("could not create stack: %w", err)
	}

	if !opts.Quiet {
		sink.Infof(diag.Message("", "Created stack '%s'"), stack.Ref())
	}

	if opts.ManagedEnvironment {
		managedEnv := stack.ConfigLocation().ManagedEnvironment
		if managedEnv == "" {
			return nil, fmt.Errorf("%w; remove it with `pulumi stack rm %s`", ErrCreatedWithoutManagedEnvironment,
				stack.Ref().FullyQualifiedName())
		}
		if !opts.Quiet {
			sink.Infof(diag.Message("", "Created environment %s for stack configuration"), managedEnv)
		}
		ps.Environment = newManagedEnvironmentPlaceholder()
		needsSave = true
	}

	if escEnvironment != "" {
		// Shared helper without a *cobra.Command writer; uses process stdout.
		fmt.Printf("Created environment %s for stack configuration\n", escEnvironment) //nolint:forbidigo
	}

	// Now that we've created the stack, we'll write out any necessary configuration changes.
	if needsSave {
		err = SaveProjectStack(ctx, stack, ps, opts.ConfigFile)
		if err != nil {
			return nil, managedStackCreatedError(opts, stack, fmt.Errorf("%w: %w", ErrSaveStackConfig, err))
		}
	}

	if opts.SetCurrent {
		if err = state.SetCurrentStack(ws, state.BackendURLKey(b), stack.Ref().FullyQualifiedName().String()); err != nil {
			return nil, managedStackCreatedError(opts, stack, fmt.Errorf("%w: %w", ErrSelectCreatedStack, err))
		}
	}

	return stack, nil
}

func managedStackCreatedError(opts CreateStackOptions, stack backend.Stack, err error) error {
	if !opts.ManagedEnvironment {
		return err
	}
	return ManagedStackCreatedError(err, stack.Ref(), "")
}

// ManagedStackCreatedError extends err, from a step after stack ref and its ESC environment were created, with how to
// remove them. A non-empty alternative is offered first as another way to recover.
//
// The name is fully qualified because `pulumi new --dir` reports it outside the project directory.
func ManagedStackCreatedError(err error, ref backend.StackReference, alternative string) error {
	name := ref.FullyQualifiedName()
	recovery := fmt.Sprintf("remove them with `pulumi stack rm %s`", name)
	if alternative != "" {
		recovery = alternative + ", or " + recovery
	}
	return fmt.Errorf("%w. Stack %s and its ESC environment were created; %s", err, name, recovery)
}

func CopyEntireConfigMap(
	ctx context.Context,
	ssml SecretsManagerLoader,
	currentStack backend.Stack,
	currentProjectStack *workspace.ProjectStack,
	destinationStack backend.Stack,
	destinationProjectStack *workspace.ProjectStack,
) (bool, error) {
	var decrypter config.Decrypter
	currentConfig := currentProjectStack.Config
	currentEnvironments := currentProjectStack.Environment

	if currentConfig.HasSecureValue() {
		dec, state, decerr := ssml.GetDecrypter(ctx, currentStack, currentProjectStack)
		if decerr != nil {
			return false, decerr
		}
		contract.Assertf(
			state == SecretsManagerUnchanged,
			"We're reading a secure value so the encryption information must be present already",
		)
		decrypter = dec
	} else {
		decrypter = config.NewPanicCrypter()
	}

	encrypter, _, cerr := ssml.GetEncrypter(ctx, destinationStack, destinationProjectStack)
	if cerr != nil {
		return false, cerr
	}

	newProjectConfig, err := currentConfig.Copy(decrypter, encrypter)
	if err != nil {
		return false, err
	}

	var requiresSaving bool
	for key, val := range newProjectConfig {
		err = destinationProjectStack.Config.Set(key, val, false)
		if err != nil {
			return false, err
		}
		requiresSaving = true
	}

	if currentEnvironments != nil && len(currentEnvironments.Imports()) > 0 {
		destinationProjectStack.Environment = currentEnvironments
		requiresSaving = true
	}

	return requiresSaving, nil
}

func SaveSnapshot(ctx context.Context, s backend.Stack, snapshot *deploy.Snapshot, force bool) error {
	stackName := s.Ref().Name()
	var errs []error
	for _, res := range snapshot.Resources {
		if res.URN.Stack() != stackName.Q() {
			msg := fmt.Sprintf("resource '%s' is from a different stack (%s != %s)",
				res.URN, res.URN.Stack(), stackName)
			if force {
				// If --force was passed, just issue a warning and proceed anyway.
				// Note: we could associate this diagnostic with the resource URN
				// we have.  However, this sort of message seems to be better as
				// something associated with the stack as a whole.
				cmdutil.Diag().Warningf(diag.Message("" /*urn*/, msg))
			} else {
				// Otherwise, gather up an error so that we can quit before doing damage.
				errs = append(errs, errors.New(msg))
			}
		}
	}
	// Validate the stack. If --force was passed, issue an error if validation fails. Otherwise, issue a warning.
	if !backend.DisableIntegrityChecking {
		if err := snapshot.VerifyIntegrity(); err != nil {
			msg := fmt.Sprintf("state file contains errors: %v", err)
			if force {
				cmdutil.Diag().Warningf(diag.Message("", msg))
			} else {
				errs = append(errs, errors.New(msg))
			}
		}
	}
	if len(errs) != 0 {
		errs = append(errs, errors.New("importing this file could be dangerous; rerun with --force to proceed anyway"))
		return errors.Join(errs...)
	}

	// Explicitly clear-out any pending operations.
	if snapshot.PendingOperations != nil {
		for _, op := range snapshot.PendingOperations {
			msg := fmt.Sprintf(
				"removing pending operation '%s' on '%s' from snapshot", op.Type, op.Resource.URN,
			)
			cmdutil.Diag().Warningf(diag.Message(op.Resource.URN, msg))
		}

		snapshot.PendingOperations = nil
	}

	snapshot.Metadata.ManualEditMetadata = cmd.ManualEditMetadata(ctx)
	dep, err := stack.SerializeUntypedDeployment(ctx, snapshot, nil /*opts*/)
	if err != nil {
		return fmt.Errorf("constructing deployment for upload: %w", err)
	}

	// Now perform the deployment.
	if err = backend.ImportStackDeployment(ctx, s, dep); err != nil {
		return fmt.Errorf("could not import deployment: %w", err)
	}
	return nil
}

// RequireCloudStack resolves the named stack (or the current stack when empty), requires that
// it lives on the Pulumi Cloud backend, and returns the cloud API client along with the
// StackIdentifier needed to address the stack via REST API endpoints.
func RequireCloudStack(
	ctx context.Context, sink diag.Sink, ws pkgWorkspace.Context, lm cmdBackend.LoginManager,
	stackName string,
) (*client.Client, client.StackIdentifier, error) {
	opts := display.Options{Color: cmdutil.GetGlobalColorization()}

	s, err := RequireStack(ctx, sink, ws, lm, stackName, LoadOnly, opts, "")
	if err != nil {
		return nil, client.StackIdentifier{}, fmt.Errorf("resolving stack: %w", err)
	}
	cloudStack, ok := s.(httpstate.Stack)
	if !ok {
		return nil, client.StackIdentifier{},
			errors.New("this command requires the Pulumi Cloud backend; run `pulumi login`")
	}
	be := cloudStack.Backend().(httpstate.Backend)
	return be.Client(), cloudStack.StackIdentifier(), nil
}
