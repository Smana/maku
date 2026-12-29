// SPDX-License-Identifier: Apache-2.0

package skillrec

import "slices"

// Visible is cs without the cards whose key is among dismissed, whatever evidence came since.
func Visible(cs []Card, dismissed []string) []Card {
	return slices.DeleteFunc(slices.Clone(cs), func(c Card) bool { return slices.Contains(dismissed, c.Key) })
}
