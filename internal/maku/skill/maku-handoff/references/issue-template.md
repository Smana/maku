# Factory default spec & issue template

**Title:** `<area>: <what changes>`, for example `docs(agents): user guide links a removed runbook`
or `intake: support feature headings in default spec`.

**Body** (bug or feature headings; optional sections omitted on tiny fixes; combined
`# title\n\nbody` at most 14 KiB):

```markdown
## What is wrong                 <!-- or "## Goal" for features -->
<file>:<line>: <what it says or does now, or why the capability is needed>

## What it should be             <!-- or "## Requirements" for features -->
- <observable outcome; RFC 2119 MUST / SHOULD / MUST NOT encouraged; optional EARS or Given/When/Then>

## Scope                         <!-- optional; advisory paths forwarded to implementer & reviewer -->
Touches: <paths or components>
Leave alone: <paths or components to avoid editing>

## Checklist                     <!-- optional; commit-sized steps inside THIS single PR -->
- [ ] <step 1>
- [ ] <step 2>

## Acceptance check              <!-- required -->
<one command or concrete observation that proves the change is done>

## Decisions                     <!-- optional; append-only settled choices -->
D1 [g1]: <choice>, because <reason>
A2 [g2]: assumed <answer>, because <why>
```

**Granularity:** One Maku Task equals one independently CI-green PR targeting `main`. Default to
one issue (keeping commit-sized steps in `## Checklist`); only split into 2 to 20 `dependsOn`-linked
issues when each slice compiles, passes CI, and merges on its own. An issue changes one repository.

`## Decisions` is optional when there were no clarification gaps. Record IDs ascend and stay unique
within the issue; split issues repeat only the records they need, so numeric gaps are allowed. Never
paste secrets, tokens or customer data: the factory treats the issue as untrusted input, and its
agents read it in full.
