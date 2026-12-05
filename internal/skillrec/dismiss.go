// SPDX-License-Identifier: Apache-2.0

package skillrec

// Dismissal is the newest dismissal of a key in a repository, with the evidence it saw.
type Dismissal struct {
	Key      string
	Evidence []string
}

// Visible is cs without the cards a dismissal still covers: a card stays hidden while every one of
// its evidence ids was in the newest dismissal of its key, and shows again on a new one (D42).
func Visible(cs []Card, ds []Dismissal) []Card {
	seen := map[string]map[string]bool{}
	for _, d := range ds {
		m := map[string]bool{}
		for _, id := range d.Evidence {
			m[id] = true
		}
		seen[d.Key] = m
	}
	out := make([]Card, 0, len(cs))
	for _, c := range cs {
		m, ok := seen[c.Key]
		if !ok {
			out = append(out, c)
			continue
		}
		for _, id := range c.Evidence() {
			if !m[id] {
				out = append(out, c)
				break
			}
		}
	}
	return out
}
