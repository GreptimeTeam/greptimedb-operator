// Copyright 2025 Greptime Team
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Command check-agent-skills validates the agent skill format under
// .agents/skills. Each skill is a directory named <skill-name> containing a
// SKILL.md whose YAML frontmatter declares a name (matching the directory
// name) and a description. The frontmatter is parsed as real YAML so that
// malformed values such as an unquoted ":" inside the description are caught.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"sigs.k8s.io/yaml"
)

// skillFrontmatter is the subset of a SKILL.md frontmatter this checker cares
// about. Unknown keys are ignored so skills can grow extra metadata later.
type skillFrontmatter struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("All agent skills are well-formed.")
}

func run() error {
	const skillsDir = ".agents/skills"
	entries, err := os.ReadDir(skillsDir)
	if err != nil {
		return fmt.Errorf("read %s: %w", skillsDir, err)
	}

	var errs []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		skillName := entry.Name()
		skillFile := filepath.Join(skillsDir, skillName, "SKILL.md")
		if err := checkSkill(skillFile, skillName); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", skillFile, err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "\n"))
	}
	return nil
}

func checkSkill(path, wantName string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("missing %s", path)
	}
	text := string(data)
	if !strings.HasPrefix(text, "---\n") {
		return fmt.Errorf("must start with a '---' frontmatter block")
	}

	rest := strings.TrimPrefix(text, "---\n")
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return fmt.Errorf("has no closing '---'")
	}

	var fm skillFrontmatter
	if err := yaml.Unmarshal([]byte(rest[:end]), &fm); err != nil {
		return fmt.Errorf("frontmatter is not valid YAML: %w", err)
	}
	if fm.Name == "" {
		return fmt.Errorf("frontmatter is missing a non-empty 'name'")
	}
	if fm.Description == "" {
		return fmt.Errorf("frontmatter is missing a non-empty 'description'")
	}
	if fm.Name != wantName {
		return fmt.Errorf("frontmatter 'name' (%q) does not match its directory (%q)", fm.Name, wantName)
	}
	return nil
}
