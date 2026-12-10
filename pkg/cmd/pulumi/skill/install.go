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

package skill

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pulumi/pulumi/sdk/v3/go/common/util/agentdetect"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
)

const markerFile = ".pulumi-skill.json"

// marker is the content of the marker file that `pulumi skill install` writes into every skill it installs. It
// tells installed skills apart from skills installed by something else, and edited skills from unedited ones.
type marker struct {
	// Version is the tag of the release the skill was installed from.
	Version string `json:"version"`
	// Hash is the SHA-256 hash of the skill's files as installed.
	Hash string `json:"hash"`
}

// target is a skills directory that `pulumi skill install` installs into.
type target struct {
	// dir is the skills directory, such as ~/.agents/skills.
	dir string
	// label names the agents that read dir, for the command's output.
	label string
}

// globalTargets returns the skills directories in home to install into. Claude Code gets its own skills directory if
// it is installed. Every other agent that agentdetect finds reads ~/.agents/skills, which is only created when one of
// them is installed, or when Claude Code isn't, so that users of only Claude Code don't get a directory no agent reads.
func globalTargets(home string) []target {
	installed := agentdetect.Installed(os.Getenv, home)
	claudeDir, claude := installed["claude"]
	_, err := os.Stat(filepath.Join(home, ".agents"))

	var targets []target
	if err == nil || !claude || len(installed) > 1 {
		targets = append(targets, target{dir: filepath.Join(home, ".agents", "skills"), label: "most coding agents"})
	}
	if claude {
		targets = append(targets, target{dir: filepath.Join(claudeDir, "skills"), label: "Claude Code"})
	}
	return targets
}

func (r release) find(names []string) ([]skill, error) {
	var skills []skill
	if len(names) == 0 {
		for _, s := range r.Skills {
			if slices.Contains(defaultGroups, s.Group) {
				skills = append(skills, s)
			}
		}
		if len(skills) == 0 {
			return nil, fmt.Errorf("%s v%s has no skills this version of the Pulumi CLI installs by default; "+
				"try upgrading the Pulumi CLI", repository, r.Version)
		}
		return skills, nil
	}
	for _, name := range names {
		i := slices.IndexFunc(r.Skills, func(s skill) bool { return s.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("unknown skill %q; run `pulumi skill list` to see the available skills", name)
		}
		skills = append(skills, r.Skills[i])
	}
	return skills, nil
}

func hashDir(dir string) (string, error) {
	h := sha256.New()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil || rel == markerFile {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
		fmt.Fprintf(h, "%s\x00%d\x00", filepath.ToSlash(rel), len(data))
		h.Write(data)
		return nil
	})
	return hex.EncodeToString(h.Sum(nil)), err
}

// installState is the state of a skill's directory in a skills directory, which decides whether
// `pulumi skill install` may replace or remove it.
type installState int

const (
	// stateMissing means the skill isn't installed.
	stateMissing installState = iota
	// stateForeign means something other than `pulumi skill install` put the skill there, so it is left alone.
	stateForeign
	// stateModified means `pulumi skill install` installed the skill, but its files were changed since, so it is
	// left alone.
	stateModified
	// stateOwned means `pulumi skill install` installed the skill and its files are unchanged, so it may be
	// replaced or removed.
	stateOwned
)

func inspect(dest string) installState {
	if _, err := os.Lstat(dest); err != nil {
		return stateMissing
	}
	var m marker
	raw, err := os.ReadFile(filepath.Join(dest, markerFile))
	if err != nil || json.Unmarshal(raw, &m) != nil {
		return stateForeign
	}
	if hash, err := hashDir(dest); err != nil || hash != m.Hash {
		return stateModified
	}
	return stateOwned
}

func install(w io.Writer, dir string, rel release, skills []skill, hashes map[string]string) (int, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, ".") ||
			slices.ContainsFunc(rel.Skills, func(s skill) bool { return s.Name == name }) {
			continue
		}
		switch inspect(filepath.Join(dir, name)) {
		case stateOwned:
			if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
				return 0, fmt.Errorf("removing %s from %s: %w", name, dir, err)
			}
			fmt.Fprintf(w, "  removed %s: it is no longer part of %s\n", name, repository)
		case stateModified:
			fmt.Fprintf(w, "  kept %s: it is no longer part of %s, but was changed since Pulumi installed it\n",
				name, repository)
		case stateMissing, stateForeign:
		}
	}

	installed := 0
	for _, s := range skills {
		dest := filepath.Join(dir, s.Name)
		switch inspect(dest) {
		case stateForeign:
			fmt.Fprintf(w, "  skipped %s: it already exists and wasn't installed by Pulumi\n", s.Name)
			continue
		case stateModified:
			fmt.Fprintf(w, "  skipped %s: it was changed since Pulumi installed it; remove it to reinstall\n", s.Name)
			continue
		case stateMissing, stateOwned:
		}
		if err := writeSkill(dest, rel.Version.String(), s, hashes[s.Name]); err != nil {
			return installed, fmt.Errorf("installing %s into %s: %w", s.Name, dir, err)
		}
		installed++
	}
	return installed, nil
}

func writeSkill(dest, version string, s skill, hash string) error {
	tmp, err := os.MkdirTemp(filepath.Dir(dest), "."+s.Name+"-")
	if err != nil {
		return err
	}
	defer func() { contract.IgnoreError(os.RemoveAll(tmp)) }()

	if err := os.CopyFS(tmp, os.DirFS(s.Dir)); err != nil {
		return err
	}
	raw, err := json.Marshal(marker{Version: version, Hash: hash})
	contract.AssertNoErrorf(err, "marshaling the skill marker")
	if err := os.WriteFile(filepath.Join(tmp, markerFile), raw, 0o600); err != nil {
		return err
	}
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	return os.Rename(tmp, dest) //nolint:forbidigo // same directory
}
