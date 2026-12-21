// SPDX-License-Identifier: Apache-2.0

package roomview

import "github.com/Smana/maku/internal/summary"

// capabilities renders broker-released cloud capability findings as a compact section on the
// room card so CLI users and local agents read them without exposing raw cloud data.
func (c *card) capabilities(s summary.Summary) {
	if len(s.Capabilities) == 0 {
		return
	}
	c.line("")
	c.line(c.head("Cloud checks"))
	for _, f := range s.Capabilities {
		label := c.token(f.Target, false)
		if f.Environment != "" {
			label += " (" + c.token(f.Environment, false) + ")"
		}
		status := c.token(f.Status, false)
		sentence := c.text(f.Sentence, false)
		c.line("- " + label + " [" + status + "] — " + sentence)
	}
}
