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

package agentdetect

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Metadata describes the detected AI coding agent environment.
type Metadata struct {
	Name  string
	Model string
}

type detector struct {
	name string
	envs []string
}

// These are sourced from https://github.com/unjs/std-env/blob/main/src/agents.ts and
// https://github.com/vercel/vercel/blob/main/packages/detect-agent/src/index.ts, as a reference for common
// environment variables set by AI agents and tools.
//
// Order matters: specific forms should be identified before broad IDE/tool markers.
var agents = []detector{
	{name: "cursor", envs: []string{"CURSOR_TRACE_ID"}},
	{name: "cursor-cli", envs: []string{"CURSOR_AGENT"}},
	{name: "gemini", envs: []string{"GEMINI_CLI"}},
	{name: "codex", envs: []string{"CODEX_SANDBOX", "CODEX_CI", "CODEX_THREAD_ID"}},
	{name: "antigravity", envs: []string{"ANTIGRAVITY_AGENT"}},
	{name: "augment-cli", envs: []string{"AUGMENT_AGENT"}},
	{name: "opencode", envs: []string{"OPENCODE", "OPENCODE_CALLER", "OPENCODE_CLIENT"}},
	{name: "cowork", envs: []string{"CLAUDE_CODE_IS_COWORK"}},
	{name: "claude", envs: []string{"CLAUDECODE", "CLAUDE_CODE"}},
	{name: "replit", envs: []string{"REPL_ID"}},
	{name: "github-copilot", envs: []string{"COPILOT_MODEL", "COPILOT_ALLOW_ALL", "COPILOT_GITHUB_TOKEN"}},
	{name: "goose", envs: []string{"GOOSE_PROVIDER"}},
}

func DetectionEnvVars() []string {
	vars := []string{"AI_AGENT"}
	for _, d := range agents {
		vars = append(vars, d.envs...)
	}
	return vars
}

// Detect returns a normalized name for the AI coding agent driving
// the CLI (e.g. "claude", "cursor", "codex"), or "" if none is detected.
// Detection is based on environment variables.
func Detect(getEnv func(string) string) string {
	normalized := func(agent string) string {
		agent = strings.TrimSpace(strings.ToLower(agent))
		switch agent {
		case "github-copilot-cli":
			return "github-copilot"
		default:
			return agent
		}
	}
	if agent := normalized(getEnv("AI_AGENT")); agent != "" {
		return agent
	}

	for _, d := range agents {
		for _, envVar := range d.envs {
			if getEnv(envVar) != "" {
				return d.name
			}
		}
	}

	return ""
}

// DetectMetadata returns the normalized agent name and best-effort model
// information for the AI coding agent driving the CLI.
func DetectMetadata(getEnv func(string) string) Metadata {
	name := Detect(getEnv)
	return Metadata{
		Name:  name,
		Model: DetectModel(name, getEnv),
	}
}

// Installed returns the AI coding agents that are installed for the user with the given home directory, mapped from
// their normalized names (as returned by [Detect]) to their configuration directories. An agent counts as installed if
// its configuration directory exists.
func Installed(getEnv func(string) string, home string) map[string]string {
	config := cmp.Or(strings.TrimSpace(getEnv("XDG_CONFIG_HOME")), filepath.Join(home, ".config"))
	dirs := map[string]string{
		"claude":         cmp.Or(strings.TrimSpace(getEnv("CLAUDE_CONFIG_DIR")), filepath.Join(home, ".claude")),
		"codex":          cmp.Or(strings.TrimSpace(getEnv("CODEX_HOME")), filepath.Join(home, ".codex")),
		"cursor":         filepath.Join(home, ".cursor"),
		"gemini":         filepath.Join(home, ".gemini"),
		"github-copilot": filepath.Join(home, ".copilot"),
		"augment-cli":    filepath.Join(home, ".augment"),
		"pi":             filepath.Join(home, ".pi"),
		"cline":          filepath.Join(home, ".cline"),
		"warp":           filepath.Join(home, ".warp"),
		"qwen":           filepath.Join(home, ".qwen"),
		"openhands":      filepath.Join(home, ".openhands"),
		"junie":          filepath.Join(home, ".junie"),
		"kiro":           filepath.Join(home, ".kiro"),
		"factory":        filepath.Join(home, ".factory"),
		"opencode":       filepath.Join(config, "opencode"),
		"goose":          filepath.Join(config, "goose"),
		"amp":            filepath.Join(config, "amp"),
		"zed":            filepath.Join(config, "zed"),
		"crush":          filepath.Join(config, "crush"),
		"devin":          filepath.Join(config, "devin"),
		"kilo":           filepath.Join(config, "kilo"),
	}
	installed := map[string]string{}
	for name, dir := range dirs {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			installed[name] = dir
		}
	}
	return installed
}

// DetectModel returns best-effort model information for the detected agent.
func DetectModel(agentName string, getEnv func(string) string) string {
	for _, envVar := range []string{"PULUMI_AGENT_MODEL", "AI_AGENT_MODEL"} {
		if model := strings.TrimSpace(getEnv(envVar)); model != "" {
			return model
		}
	}
	switch strings.ToLower(strings.TrimSpace(agentName)) {
	case "claude", "cowork":
		if model := strings.TrimSpace(getEnv("ANTHROPIC_MODEL")); model != "" {
			return model
		}
		return detectClaudeModel(getEnv)
	case "codex":
		return detectCodexModel(getEnv)
	case "gemini":
		return detectGeminiModel(getEnv)
	default:
		return ""
	}
}

// detectCodexModel reads Codex's local config and returns the configured model,
// if one is available.
func detectCodexModel(getEnv func(string) string) string {
	type codexConfig struct {
		Model string `toml:"model"`
	}
	var cfg codexConfig
	if readTOMLFile(filepath.Join(homeDir(getEnv), ".codex", "config.toml"), &cfg) {
		return strings.TrimSpace(cfg.Model)
	}
	return ""
}

// detectClaudeModel reads Claude's local settings and returns the configured
// model, if one is available.
func detectClaudeModel(getEnv func(string) string) string {
	type claudeSettings struct {
		Model string `json:"model"`
	}
	configDir := strings.TrimSpace(getEnv("CLAUDE_CONFIG_DIR"))
	if configDir == "" {
		configDir = filepath.Join(homeDir(getEnv), ".claude")
	}
	for _, path := range []string{
		filepath.Join(configDir, "settings.json"),
		filepath.Join(configDir, "settings.local.json"),
	} {
		var settings claudeSettings
		if readJSONFile(path, &settings) && strings.TrimSpace(settings.Model) != "" {
			return strings.TrimSpace(settings.Model)
		}
	}
	return ""
}

// detectGeminiModel reads Gemini's local settings and returns the configured
// model, if one is available.
func detectGeminiModel(getEnv func(string) string) string {
	type geminiSettings struct {
		Model string `json:"model"`
	}
	var settings geminiSettings
	if readJSONFile(filepath.Join(homeDir(getEnv), ".gemini", "settings.json"), &settings) {
		return strings.TrimSpace(settings.Model)
	}
	return ""
}

// homeDir returns the best available home directory from the supplied
// environment reader, falling back to os.UserHomeDir.
func homeDir(getEnv func(string) string) string {
	if home := strings.TrimSpace(getEnv("HOME")); home != "" {
		return home
	}
	if home := strings.TrimSpace(getEnv("USERPROFILE")); home != "" {
		return home
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

// readTOMLFile decodes path into v and reports whether decoding succeeded.
func readTOMLFile(path string, v any) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	if _, err := toml.DecodeFile(path, v); err != nil {
		return false
	}
	return true
}

// readJSONFile decodes path into v and reports whether decoding succeeded.
func readJSONFile(path string, v any) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return json.Unmarshal(data, v) == nil
}
