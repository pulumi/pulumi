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

package analyzer

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/xeipuuv/gojsonschema"
)

// PolicyPackConfigFile is the content of a policy pack config file (--policy-pack-config).
type PolicyPackConfigFile struct {
	// Config is the policy config: the "policies" key of a version 2 file, or every key that isn't reserved in an
	// unversioned one.
	Config map[string]plugin.AnalyzerPolicyConfig
	// Environments are the ESC environments named by the "environments" key.
	Environments []string
	// Exceptions are the policy exceptions of a version 2 file's "exceptions" key.
	Exceptions PolicyExceptions
}

// LoadPolicyPackConfigFromFile loads the JSON config from a file.
func LoadPolicyPackConfigFromFile(file string) (map[string]plugin.AnalyzerPolicyConfig, error) {
	f, err := LoadPolicyPackConfigFile(file)
	if err != nil {
		return nil, err
	}
	return f.Config, nil
}

// LoadPolicyPackConfigAndEnvironmentsFromFile loads policy pack config and
// ESC environment references from a JSON config file. The "environments" key,
// if present, is extracted and returned separately; the remaining keys are
// parsed as policy config.
func LoadPolicyPackConfigAndEnvironmentsFromFile(
	file string,
) (map[string]plugin.AnalyzerPolicyConfig, []string, error) {
	f, err := LoadPolicyPackConfigFile(file)
	if err != nil {
		return nil, nil, err
	}
	return f.Config, f.Environments, nil
}

// LoadPolicyPackConfigFile loads a policy pack config file, separating the reserved keys from the policy config and
// parsing its exceptions.
func LoadPolicyPackConfigFile(file string) (*PolicyPackConfigFile, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return parsePolicyPackConfig(b)
}

// ParsePolicyPackConfigFromAPI parses the config returned from the service.
func ParsePolicyPackConfigFromAPI(config map[string]*json.RawMessage) (map[string]plugin.AnalyzerPolicyConfig, error) {
	result := map[string]plugin.AnalyzerPolicyConfig{}
	for k, v := range config {
		if v == nil {
			continue
		}

		var enforcementLevel apitype.EnforcementLevel
		var properties map[string]any

		props := make(map[string]any)
		if err := json.Unmarshal(*v, &props); err != nil {
			return nil, err
		}

		el, err := extractEnforcementLevel(props)
		if err != nil {
			return nil, fmt.Errorf("parsing enforcement level for %q: %w", k, err)
		}
		enforcementLevel = el
		if len(props) > 0 {
			properties = props
		}

		// Don't bother including empty configs.
		if enforcementLevel == "" && len(properties) == 0 {
			continue
		}

		result[k] = plugin.AnalyzerPolicyConfig{
			EnforcementLevel: enforcementLevel,
			Properties:       properties,
		}
	}
	return result, nil
}

func parsePolicyPackConfig(b []byte) (*PolicyPackConfigFile, error) {
	// Gracefully allow empty content.
	if strings.TrimSpace(string(b)) == "" {
		return &PolicyPackConfigFile{}, nil
	}

	config := make(map[string]any)
	if err := json.Unmarshal(b, &config); err != nil {
		return nil, err
	}
	// A numeric "version" marks a versioned file. Otherwise, "version" is the name of a policy.
	if version, ok := config["version"].(float64); ok {
		return parsePolicyPackConfigV2(b, version)
	}

	// Extract ESC environment references if present.
	var environments []string
	if envsRaw, ok := config["environments"]; ok {
		envsSlice, ok := envsRaw.([]any)
		if !ok {
			return nil, fmt.Errorf(`"environments" must be an array of strings, got %T`, envsRaw)
		}
		environments = make([]string, 0, len(envsSlice))
		for i, v := range envsSlice {
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf(`"environments[%d]" must be a string, got %T`, i, v)
			}
			environments = append(environments, s)
		}
		delete(config, "environments")
	}

	result, err := parsePolicyConfigs(config)
	if err != nil {
		return nil, err
	}
	return &PolicyPackConfigFile{Config: result, Environments: environments}, nil
}

// parsePolicyPackConfigV2 parses a versioned config file, which nests the policy config under "policies".
func parsePolicyPackConfigV2(b []byte, version float64) (*PolicyPackConfigFile, error) {
	switch {
	case version > 2:
		return nil, fmt.Errorf("policy pack config version %v isn't supported; try upgrading the Pulumi CLI", version)
	case version != 2:
		return nil, errors.New(`"version" must be 2`)
	}
	var file struct {
		Environments []string        `json:"environments"`
		Policies     map[string]any  `json:"policies"`
		Exceptions   json.RawMessage `json:"exceptions"`
	}
	if err := json.Unmarshal(b, &file); err != nil {
		return nil, fmt.Errorf("parsing policy pack config: %w", err)
	}

	result, err := parsePolicyConfigs(file.Policies)
	if err != nil {
		return nil, err
	}
	exceptions, err := parsePolicyExceptionsBlock(file.Exceptions)
	if err != nil {
		return nil, err
	}
	return &PolicyPackConfigFile{Config: result, Environments: file.Environments, Exceptions: exceptions}, nil
}

// parsePolicyConfigs parses the config of each policy, keyed by policy name.
func parsePolicyConfigs(config map[string]any) (map[string]plugin.AnalyzerPolicyConfig, error) {
	result := make(map[string]plugin.AnalyzerPolicyConfig)
	for k, v := range config {
		var enforcementLevel apitype.EnforcementLevel
		var properties map[string]any
		switch val := v.(type) {
		case string:
			el := apitype.EnforcementLevel(val)
			if !el.IsValid() {
				return nil, fmt.Errorf("parsing enforcement level for %q: %q is not a valid enforcement level", k, val)
			}
			enforcementLevel = el
		case map[string]any:
			el, err := extractEnforcementLevel(val)
			if err != nil {
				return nil, fmt.Errorf("parsing enforcement level for %q: %w", k, err)
			}
			enforcementLevel = el
			if len(val) > 0 {
				properties = val
			}
		default:
			return nil, fmt.Errorf("parsing %q: %v is not a valid value; must be a string or object", k, v)
		}

		// Don't bother including empty configs.
		if enforcementLevel == "" && len(properties) == 0 {
			continue
		}

		result[k] = plugin.AnalyzerPolicyConfig{
			EnforcementLevel: enforcementLevel,
			Properties:       properties,
		}
	}
	return result, nil
}

// extractEnforcementLevel looks for "enforcementLevel" in the map, and if so, validates that it is a valid value, and
// if so, deletes it from the map and returns it.
func extractEnforcementLevel(props map[string]any) (apitype.EnforcementLevel, error) {
	contract.Assertf(props != nil, "props != nil")

	var enforcementLevel apitype.EnforcementLevel
	if unknown, ok := props["enforcementLevel"]; ok {
		enforcementLevelStr, isStr := unknown.(string)
		if !isStr {
			return "", fmt.Errorf("%v is not a valid enforcement level; must be a string", unknown)
		}
		el := apitype.EnforcementLevel(enforcementLevelStr)
		if !el.IsValid() {
			return "", fmt.Errorf("%q is not a valid enforcement level", enforcementLevelStr)
		}
		enforcementLevel = el
		// Remove enforcementLevel from the map.
		delete(props, "enforcementLevel")
	}
	return enforcementLevel, nil
}

// ValidatePolicyPackConfig validates the policy pack's configuration.
func validatePolicyPackConfig(
	policies []plugin.AnalyzerPolicyInfo, config map[string]plugin.AnalyzerPolicyConfig,
) ([]string, error) {
	contract.Assertf(config != nil, "contract != nil")
	var errors []string
	for _, policy := range policies {
		if policy.ConfigSchema == nil {
			continue
		}
		var props map[string]any
		if c, ok := config[policy.Name]; ok {
			props = c.Properties
		}
		if props == nil {
			props = make(map[string]any)
		}
		validationErrors, err := validatePolicyConfig(*policy.ConfigSchema, props)
		if err != nil {
			return nil, err
		}
		for _, validationError := range validationErrors {
			errors = append(errors, fmt.Sprintf("%s: %s", policy.Name, validationError))
		}
	}
	return errors, nil
}

// validatePolicyConfig validates an individual policy's configuration.
func validatePolicyConfig(schema plugin.AnalyzerPolicyConfigSchema, config map[string]any) ([]string, error) {
	var errors []string
	schemaLoader := gojsonschema.NewGoLoader(convertSchema(schema))
	documentLoader := gojsonschema.NewGoLoader(config)
	result, err := gojsonschema.Validate(schemaLoader, documentLoader)
	if err != nil {
		return nil, err
	}
	if !result.Valid() {
		for _, err := range result.Errors() {
			// Root errors are prefixed with "(root):" (e.g. "(root): foo is required"),
			// but that's just noise for our purposes, so we trim it from the message.
			msg := strings.TrimPrefix(err.String(), "(root): ")
			errors = append(errors, msg)
		}
	}
	return errors, nil
}

// ValidatePolicyPackConfig validates a policy pack configuration against the policies in the pack and their config
// schemas. Policies without a schema only accept an enforcement level.
func ValidatePolicyPackConfig(
	policies []apitype.Policy, schemaMap map[string]apitype.PolicyConfigSchema, config map[string]*json.RawMessage,
) error {
	if len(schemaMap) == 0 && len(config) > 0 {
		return errors.New("policy pack does not support configuration")
	}

	known := map[string]bool{"all": true}
	for _, policy := range policies {
		known[policy.Name] = true
	}
	names := map[string]bool{}
	for name := range schemaMap {
		known[name] = true
		names[name] = true
	}
	for name := range config {
		names[name] = true
	}

	var problems []string
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if !known[name] {
			problems = append(problems, name+": unknown policy")
			continue
		}
		policyProblems, err := validateRawPolicyConfig(name, schemaMap[name], config[name])
		if err != nil {
			return err
		}
		slices.Sort(policyProblems)
		problems = append(problems, policyProblems...)
	}
	if len(problems) > 0 {
		return errors.New("policy pack configuration is invalid: " + strings.Join(problems, ", "))
	}
	return nil
}

// validateRawPolicyConfig describes each problem with a policy's config, naming the property as "policy.property".
func validateRawPolicyConfig(
	policy string, schema apitype.PolicyConfigSchema, config *json.RawMessage,
) ([]string, error) {
	// An absent config is validated as an empty one, to report missing required properties.
	raw := json.RawMessage(`{}`)
	if config != nil {
		raw = *config
	}
	var props map[string]json.RawMessage
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil, fmt.Errorf("unable to read the configuration of policy %q: %w", policy, err)
	}

	var problems []string
	for prop := range props {
		if _, ok := schema.Properties[prop]; !ok && prop != "enforcementLevel" {
			problems = append(problems, fmt.Sprintf("%s.%s: unknown property", policy, prop))
		}
	}
	if schema.Type == "" {
		return problems, nil
	}

	result, err := gojsonschema.Validate(gojsonschema.NewGoLoader(schema), gojsonschema.NewBytesLoader(raw))
	if err != nil {
		return nil, fmt.Errorf("unable to validate schema: %w", err)
	}
	for _, e := range result.Errors() {
		switch {
		case e.Field() == "(root)":
			problems = append(problems, policy+": "+e.Description())
		case strings.HasPrefix(e.Description(), e.Field()+" "):
			problems = append(problems, policy+"."+e.Description())
		default:
			problems = append(problems, fmt.Sprintf("%s.%s: %s", policy, e.Field(), e.Description()))
		}
	}
	return problems, nil
}

func convertSchema(schema plugin.AnalyzerPolicyConfigSchema) plugin.JSONSchema {
	result := plugin.JSONSchema{}
	result["type"] = "object"
	if len(schema.Properties) > 0 {
		result["properties"] = schema.Properties
	}
	if len(schema.Required) > 0 {
		result["required"] = schema.Required
	}
	return result
}

// createConfigWithDefaults returns a new map filled-in with defaults from the policy metadata.
func createConfigWithDefaults(policies []plugin.AnalyzerPolicyInfo) map[string]plugin.AnalyzerPolicyConfig {
	result := make(map[string]plugin.AnalyzerPolicyConfig)

	// Prepare the resulting config with all defaults from the policy metadata.
	for _, policy := range policies {
		var props map[string]any

		// Set default values from the schema.
		if policy.ConfigSchema != nil {
			for k, v := range policy.ConfigSchema.Properties {
				if val, ok := v["default"]; ok {
					if props == nil {
						props = make(map[string]any)
					}
					props[k] = val
				}
			}
		}

		result[policy.Name] = plugin.AnalyzerPolicyConfig{
			EnforcementLevel: policy.EnforcementLevel,
			Properties:       props,
		}
	}

	return result
}

// ReconcilePolicyPackConfig takes metadata about each policy containing default values and config schema, and
// reconciles this with the given config to produce a new config that has all default values filled-in and then sets
// configured values.
func ReconcilePolicyPackConfig(
	policies []plugin.AnalyzerPolicyInfo,
	initialConfig map[string]plugin.AnalyzerPolicyConfig,
	config map[string]plugin.AnalyzerPolicyConfig,
) (map[string]plugin.AnalyzerPolicyConfig, []string, error) {
	// Prepare the resulting config with all defaults from the policy metadata.
	result := createConfigWithDefaults(policies)
	contract.Assertf(result != nil, "result != nil")

	// Apply initial config supplied programmatically.
	if initialConfig != nil {
		result = applyConfig(result, initialConfig)
	}

	// Apply additional config from API or CLI.
	if config != nil {
		result = applyConfig(result, config)
	}

	// Validate the resulting config.
	validationErrors, err := validatePolicyPackConfig(policies, result)
	if err != nil {
		return nil, nil, err
	}
	if len(validationErrors) > 0 {
		return nil, validationErrors, nil
	}
	return result, nil, nil
}

func applyConfig(result map[string]plugin.AnalyzerPolicyConfig,
	configToApply map[string]plugin.AnalyzerPolicyConfig,
) map[string]plugin.AnalyzerPolicyConfig {
	// Apply anything that applies to "all" policies.
	if all, hasAll := configToApply["all"]; hasAll && all.EnforcementLevel.IsValid() {
		for k, v := range result {
			result[k] = plugin.AnalyzerPolicyConfig{
				EnforcementLevel: all.EnforcementLevel,
				Properties:       v.Properties,
			}
		}
	}
	// Apply policy level config.
	for policy, givenConfig := range configToApply {
		var enforcementLevel apitype.EnforcementLevel
		var properties map[string]any

		if resultConfig, hasResultConfig := result[policy]; hasResultConfig {
			enforcementLevel = resultConfig.EnforcementLevel
			properties = resultConfig.Properties
		}

		if givenConfig.EnforcementLevel.IsValid() {
			enforcementLevel = givenConfig.EnforcementLevel
		}
		if len(givenConfig.Properties) > 0 && properties == nil {
			properties = make(map[string]any)
		}
		maps.Copy(properties, givenConfig.Properties)
		result[policy] = plugin.AnalyzerPolicyConfig{
			EnforcementLevel: enforcementLevel,
			Properties:       properties,
		}
	}
	return result
}
