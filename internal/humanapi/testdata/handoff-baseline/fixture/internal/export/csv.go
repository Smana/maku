// SPDX-License-Identifier: Apache-2.0

// Package export writes and reads orders as CSV.
package export

import "strings"

// ParseHeader returns the column names of the first line, or nil when there is none.
func ParseHeader(file string) []string {
	line, _, _ := strings.Cut(file, "\n")
	if line == "" {
		return nil
	}
	return strings.Split(line, ",")
}

// LoadRow returns the rows after the header.
func LoadRow(file string) []string {
	lines := strings.Split(file, "\n")
	if len(lines) < 2 {
		return nil
	}
	return lines[1 : len(lines)-1]
}
