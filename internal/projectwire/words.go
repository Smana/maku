// SPDX-License-Identifier: Apache-2.0

package projectwire

import (
	"strconv"
	"strings"
)

// IssueName is an issue or a pull request as someone in repository home names it: web#19 under home's owner,
// octo/lib#19 under another, and #19 when repository is empty.
func IssueName(home, repository string, number int) string {
	if SameOwner(home, repository) {
		_, repository, _ = strings.Cut(repository, "/")
	}
	return repository + "#" + strconv.Itoa(number)
}

// AndList is names as a sentence lists them: "a", "a and b", "a, b and c".
func AndList(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " and " + names[last]
}
