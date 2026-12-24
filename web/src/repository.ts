// SPDX-License-Identifier: Apache-2.0

// Repository names as the Web UI's pickers and filters spell them. GitHub reads an owner and a
// name without regard to case, and the broker's store and planner keep both lower case, but a
// Room, a handoff answer and the served list each carry the spelling of whoever wrote them: one
// repository could read Smana/image-gallery in one option and smana/image-gallery in the next
// (#877). Every selector spells a repository one way, lower case, and lists it once.

// canonicalRepository is repo trimmed and in lower case: the one spelling a selector shows and
// the filter asks for. "" when repo is blank or missing.
export function canonicalRepository(repo: string | null | undefined): string {
  return typeof repo === "string" ? repo.trim().toLowerCase() : "";
}

// uniqueRepositories is names with each repository once, in its canonical spelling, in order;
// a blank or missing name is left out.
export function uniqueRepositories(names: Iterable<string | null | undefined>): string[] {
  const seen = new Set<string>();
  for (const name of names) {
    const repo = canonicalRepository(name);
    if (repo) seen.add(repo);
  }
  return [...seen].sort();
}
