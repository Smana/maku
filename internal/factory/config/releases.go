// SPDX-License-Identifier: Apache-2.0

package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"

	"sigs.k8s.io/yaml"
)

// Releases is the pattern of the tags a repository publishes as versions, such as "v*": the releases key of the
// .github/maku.yaml on its default branch. "" is a repository that publishes none.
type Releases string

// maxReleases bounds the pattern, in bytes.
const maxReleases = 100

// ReadReleases reads the releases key of a repository's file: "" for a file that has none. What else is wrong in the
// file is not its fault.
func ReadReleases(file []byte) (Releases, error) {
	j, err := yaml.YAMLToJSON(file)
	if err != nil {
		return "", fmt.Errorf("releases: the file is not YAML: %w", err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(j, &root); err != nil {
		return "", errors.New("releases: the file is not a mapping")
	}
	value, ok := root["releases"]
	if !ok {
		return "", nil
	}
	return ParseReleases(value)
}

// ParseReleases reads the key's value. The merge policies in the same file are regular expressions and GitHub
// Actions filters tags with a +: a pattern written so would match no tag, and what waits for a version would wait
// for good, so both are refused.
func ParseReleases(value []byte) (Releases, error) {
	var pattern string
	if err := json.Unmarshal(value, &pattern); err != nil || pattern == "" {
		return "", errors.New(`releases: write the pattern of the tags that are versions, such as "v*"`)
	}
	if _, err := path.Match(pattern, ""); err != nil || len(pattern) > maxReleases || strings.ContainsAny(pattern, "^$+(){}|\\ ") {
		return "", fmt.Errorf(`releases: %q is not a tag pattern: write it with *, ? and [0-9], such as "v*"`, pattern)
	}
	return Releases(pattern), nil
}

// Has reports whether tag is one of the versions. A * stops at a slash, as in GitHub Actions.
func (r Releases) Has(tag string) bool {
	ok, err := path.Match(string(r), tag)
	return ok && err == nil && r != ""
}
