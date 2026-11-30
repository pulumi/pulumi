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

package ui

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	survey "github.com/AlecAivazis/survey/v2"
	surveycore "github.com/AlecAivazis/survey/v2/core"
	"github.com/AlecAivazis/survey/v2/terminal"
	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	"github.com/pulumi/pulumi/pkg/v3/util/terminalstatus"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/result"
)

// Make sure we set `surveycore.DisableColor` to true exactly once, to avoid data races.
// We only ever set `DisableColor` to true, so we don't have to worry about it needing to be reset.
var disableSurveyColorOnce = sync.OnceFunc(func() { surveycore.DisableColor = true })

func SurveyIcons(color colors.Colorization) survey.AskOpt {
	return survey.WithIcons(func(icons *survey.IconSet) {
		icons.Question = survey.Icon{}
		icons.SelectFocus = survey.Icon{Text: color.Colorize(colors.BrightGreen + ">" + colors.Reset)}
	})
}

// Ask multiple survey based questions.
//
// Ctrl-C will go back in the stack, and valid answers will go forward.
func SurveyStack(interactions ...func() error) error {
	for i := 0; i < len(interactions); {
		err := interactions[i]()
		switch err {
		// No error, so go to the next interaction.
		case nil:
			i++
		// We have received an interrupt, so go back to the previous interaction.
		case terminal.InterruptErr:
			// If we have received in interrupt at the beginning of the stack,
			// the user has asked to go back to before the stack. We can't do
			// that, so we just return the interrupt.
			if i == 0 {
				return err
			}
			i--
		// We have received an unexpected error, so return it.
		default:
			return err
		}
	}
	return nil
}

// PromptForValue prompts the user for a value with a defaultValue preselected. Hitting enter accepts the
// default. If yes is true, defaultValue is returned without prompting. isValidFn is an optional parameter;
// when specified, it will be run to validate that value entered. When this function returns a non nil error
// validation is assumed to have failed and an error is printed. The error returned by isValidFn is also displayed
// to provide information about why the validation failed. A period is appended to this message. `PromptForValue` then
// prompts again.
func PromptForValue(
	yes bool, valueType string, defaultValue string, secret bool,
	isValidFn func(value string) error, opts display.Options,
) (string, error) {
	var value string
	for {
		// If we are auto-accepting the default (--yes), just set it and move on to validating.
		// Otherwise, prompt the user interactively for a value.
		if yes {
			value = defaultValue
		} else {
			var prompt string
			if valueType == "" && defaultValue == "" {
				// No need to print anything, this is a full line / blank prompt.
			} else if defaultValue == "" {
				prompt = opts.Color.Colorize(
					fmt.Sprintf("%s%s%s", colors.SpecPrompt, valueType, colors.Reset))
			} else {
				defaultValuePrompt := defaultValue
				if secret {
					defaultValuePrompt = "[secret]"
				}

				prompt = opts.Color.Colorize(
					fmt.Sprintf("%s%s%s (%s)", colors.SpecPrompt, valueType, colors.Reset, defaultValuePrompt))
			}

			// Read the value.
			var err error
			finishPrompt := terminalstatus.NeedsInput(opts.Stderr)
			if secret {
				value, err = cmdutil.ReadConsoleNoEcho(prompt)
			} else {
				value, err = cmdutil.ReadConsole(prompt)
			}
			finishPrompt()
			if err != nil {
				return "", err
			}
			value = strings.TrimSpace(value)

			// If the user simply hit ENTER, choose the default value.
			if value == "" {
				value = defaultValue
			}
		}

		// Ensure the resulting value is valid; note that we even validate the default, since sometimes
		// we will have invalid default values, like "" for the project name.
		if isValidFn != nil {
			validationError := isValidFn(value)
			if validationError == ErrRetryPromptForValue {
				continue
			} else if validationError != nil {
				// Authentication errors should not be treated as validation failures.
				if errors.Is(validationError, backenderr.LoginRequiredError{}) ||
					errors.Is(validationError, backenderr.ErrForbidden) {
					return "", validationError
				}
				// If validation failed, let the user know. If interactive, we will print the error and
				// prompt the user again; otherwise, in the case of --yes, we fail and report an error.
				var err error
				if valueType == "" {
					err = fmt.Errorf("Sorry, '%s' is not valid: %w", value, validationError)
				} else {
					err = fmt.Errorf("Sorry, '%s' is not a valid %s: %w", value, valueType, validationError)
				}
				if yes {
					return "", err
				}
				// Helper used by many commands; uses process stdout for
				// interactive prompt validation feedback.
				fmt.Printf("%s\n", err) //nolint:forbidigo
				continue
			}
		}

		break
	}

	return value, nil
}

var ErrRetryPromptForValue = errors.New("Try again")

// PromptUserSkippable wraps over promptUser making it skippable through the "yes" parameter
// commonly being the value of the --yes flag used in each command.
// If yes is true, defaultValue is returned without prompting.
func PromptUserSkippable(yes bool, msg string, options []string, defaultOption string,
	colorization colors.Colorization,
) string {
	if yes {
		return defaultOption
	}
	return PromptUser(msg, options, defaultOption, colorization)
}

// PromptUser prompts the user for a value with a list of options. Hitting enter accepts the
// default.
func PromptUser(
	msg string,
	options []string,
	defaultOption string,
	colorization colors.Colorization,
	surveyAskOpts ...survey.AskOpt,
) string {
	response, _ := PromptUserErr(msg, options, defaultOption, colorization, surveyAskOpts...)
	return response
}

// SurveyStdio routes survey prompts through the given streams when they are file-backed (survey
// needs real file handles for terminal control), and returns nothing otherwise so survey falls
// back to its defaults.
func SurveyStdio(in io.Reader, out io.Writer) []survey.AskOpt {
	fin, inOK := in.(terminal.FileReader)
	fout, outOK := out.(terminal.FileWriter)
	if !inOK || !outOK {
		return nil
	}
	return []survey.AskOpt{survey.WithStdio(fin, fout, fout)}
}

// PromptUserErr is like PromptUser but returns the survey error (for example the user pressing
// Ctrl-C) instead of swallowing it, so callers can distinguish cancellation from a chosen option.
func PromptUserErr(
	msg string,
	options []string,
	defaultOption string,
	colorization colors.Colorization,
	surveyAskOpts ...survey.AskOpt,
) (string, error) {
	var response string
	if err := askSelect(msg, nil, options, defaultOption, colorization, &response, surveyAskOpts...); err != nil {
		return "", err
	}
	return response, nil
}

// PromptUserIndexErr is like PromptUserErr but identifies the selection by index rather than by
// value, so callers need not map display labels back to what they represent. When answerLabel
// returns a label for the chosen option, that label and the option replace the question on one line.
func PromptUserIndexErr(
	msg string,
	answerLabel func(option string) string,
	options []string,
	colorization colors.Colorization,
	surveyAskOpts ...survey.AskOpt,
) (int, error) {
	var response surveycore.OptionAnswer
	if err := askSelect(msg, answerLabel, options, "", colorization, &response, surveyAskOpts...); err != nil {
		return 0, err
	}
	return response.Index, nil
}

func askSelect(
	msg string,
	answerLabel func(option string) string,
	options []string,
	defaultOption string,
	colorization colors.Colorization,
	response any,
	surveyAskOpts ...survey.AskOpt,
) error {
	prompt := "\b" + colorization.Colorize(colors.SpecPrompt+msg+colors.Reset)
	disableSurveyColorOnce()

	allSurveyAskOpts := append(
		surveyAskOpts,
		survey.WithIcons(func(icons *survey.IconSet) {
			icons.Question = survey.Icon{}
			icons.SelectFocus = survey.Icon{Text: colorization.Colorize(colors.BrightGreen + ">" + colors.Reset)}
		}),
	)

	sel := &survey.Select{
		Message: prompt,
		Options: options,
	}
	// survey rejects any non-nil default that is not one of the options, including "".
	if defaultOption != "" {
		sel.Default = defaultOption
	}
	if answerLabel != nil {
		return AskOne(&labeledSelect{sel, answerLabel, colorization}, response, allSurveyAskOpts...)
	}
	return AskOne(sel, response, allSurveyAskOpts...)
}

// labeledSelect is a select prompt that can show a label in place of the question once answered.
type labeledSelect struct {
	*survey.Select
	label func(option string) string
	color colors.Colorization
}

func (s *labeledSelect) Cleanup(config *survey.PromptConfig, val any) error {
	answer := val.(surveycore.OptionAnswer).Value
	label := s.label(answer)
	if label == "" {
		return s.Select.Cleanup(config, val)
	}
	if err := s.NewCursor().Restore(); err != nil {
		return err
	}
	line := label + " " + s.color.Colorize(colors.SpecSubHeadline+answer+colors.Reset)
	return s.Render(`{{ . }}{{ "\n" }}`, line)
}

// AskOne runs a Survey prompt while reporting that the terminal is waiting for user input.
func AskOne(prompt survey.Prompt, response any, opts ...survey.AskOpt) error {
	finishPrompt := func() {}
	defer func() { finishPrompt() }()
	opts = append(opts, func(options *survey.AskOptions) error {
		finishPrompt = terminalstatus.NeedsInput(options.Stdio.Err)
		return nil
	})
	return survey.AskOne(prompt, response, opts...)
}

// PromptUserMultiSkippable wraps over promptUserMulti making it skippable through the "yes" parameter
// commonly being the value of the --yes flag used in each command.
// If yes is true, defaultValue is returned without prompting.
func PromptUserMultiSkippable(yes bool, msg string, options []string, defaultOptions []string,
	colorization colors.Colorization,
) []string {
	if yes {
		return defaultOptions
	}
	return PromptUserMulti(msg, options, defaultOptions, colorization)
}

// PromptUserMulti prompts the user for a value with a list of options, allowing to select none or multiple options.
// defaultOptions is a set of values to be selected by default.
func PromptUserMulti(msg string, options []string, defaultOptions []string, colorization colors.Colorization) []string {
	confirmationHint := " (use enter to accept the current selection)"

	prompt := "\b" + colorization.Colorize(colors.SpecPrompt+msg+colors.Reset) + confirmationHint

	disableSurveyColorOnce()
	surveyIcons := survey.WithIcons(func(icons *survey.IconSet) {
		icons.Question = survey.Icon{}
		icons.SelectFocus = survey.Icon{Text: colorization.Colorize(colors.BrightGreen + ">" + colors.Reset)}
	})

	var response []string
	if err := AskOne(&survey.MultiSelect{
		Message: prompt,
		Options: options,
		Default: defaultOptions,
	}, &response, surveyIcons); err != nil {
		return []string{}
	}
	return response
}

func ConfirmPrompt(prompt string, name string, opts display.Options) bool {
	out := opts.Stdout
	if out == nil {
		// Helper used by many commands without a *cobra.Command writer.
		out = os.Stdout //nolint:forbidigo
	}
	in := opts.Stdin
	if in == nil {
		in = os.Stdin
	}
	clearStatus := terminalstatus.NeedsInput(opts.Stderr)
	defer clearStatus()

	if prompt != "" {
		fmt.Fprint(out,
			opts.Color.Colorize(
				fmt.Sprintf("%s%s%s\n", colors.SpecAttention, prompt, colors.Reset)))
	}

	fmt.Fprint(out,
		opts.Color.Colorize(
			fmt.Sprintf("%sPlease confirm that this is what you'd like to do by typing `%s%s%s`:%s ",
				colors.SpecAttention, colors.SpecPrompt, name, colors.SpecAttention, colors.Reset)))

	reader := bufio.NewReader(in)
	line, _ := reader.ReadString('\n')
	return strings.TrimSpace(line) == name
}

// ConfirmDeletion runs the standard confirmation flow shared by destructive
// commands (delete/remove/cancel). It returns nil when the caller should
// proceed, and a non-nil error to return directly from RunE otherwise.
//
// The flow is:
//   - if yes is true (the --yes flag), proceed without prompting;
//   - if the session is non-interactive, return ErrNonInteractiveRequiresYes so
//     callers must pass --yes in scripts and CI;
//   - otherwise prompt and require the user to type confirmText, bailing (via
//     result.FprintBailf) if they decline.
//
// confirmText is what the user must type to confirm. Pass the entity's name or
// id so the user reaffirms exactly what they are deleting. For values that are
// cumbersome to retype (for example UUIDs) pass a short word such as the command
// verb ("remove", "cancel") instead.
func ConfirmDeletion(
	yes, interactive bool, prompt, confirmText string, w io.Writer, opts display.Options,
) error {
	if yes {
		return nil
	}
	if !interactive {
		return backenderr.ErrNonInteractiveRequiresYes
	}
	if !ConfirmPrompt(prompt, confirmText, opts) {
		return result.FprintBailf(w, "confirmation declined")
	}
	return nil
}
