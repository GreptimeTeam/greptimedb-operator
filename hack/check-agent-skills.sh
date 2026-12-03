#!/usr/bin/env bash
# Copyright 2025 Greptime Team
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
# http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# Validates the agent skill format under .agents/skills. Each skill is a
# directory named <skill-name> containing a SKILL.md whose YAML frontmatter
# declares a `name` (matching the directory name) and a `description`.

set -o errexit
set -o nounset
set -o pipefail

SKILLS_DIR=".agents/skills"
fail=0

for skill_dir in "${SKILLS_DIR}"/*/; do
  [[ -d "${skill_dir}" ]] || continue

  skill_name="$(basename "${skill_dir}")"
  skill_file="${skill_dir}SKILL.md"

  if [[ ! -f "${skill_file}" ]]; then
    echo "ERROR: missing ${skill_file}" >&2
    fail=1
    continue
  fi

  if [[ "$(head -n 1 "${skill_file}")" != "---" ]]; then
    echo "ERROR: ${skill_file} must start with a '---' frontmatter block" >&2
    fail=1
    continue
  fi

  # The frontmatter is everything between the first and second '---' lines.
  frontmatter="$(awk 'NR==1 { next } /^---$/ { exit } { print }' "${skill_file}")"

  if ! grep -qE '^name:[[:space:]]+[^[:space:]]' <<< "${frontmatter}"; then
    echo "ERROR: ${skill_file} frontmatter is missing a non-empty 'name:' field" >&2
    fail=1
  fi

  if ! grep -qE '^description:[[:space:]]+[^[:space:]]' <<< "${frontmatter}"; then
    echo "ERROR: ${skill_file} frontmatter is missing a non-empty 'description:' field" >&2
    fail=1
  fi

  name_value="$(grep -E '^name:[[:space:]]+' <<< "${frontmatter}" | head -n 1 | sed 's/^name:[[:space:]]*//')"
  if [[ "${name_value}" != "${skill_name}" ]]; then
    echo "ERROR: ${skill_file} 'name:' (${name_value}) does not match its directory (${skill_name})" >&2
    fail=1
  fi
done

if [[ "${fail}" -ne 0 ]]; then
  exit 1
fi

echo "All agent skills are well-formed."
