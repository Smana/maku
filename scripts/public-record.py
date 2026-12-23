#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Collects Maku's public record from GitHub's public data (docs/concepts/record.md).

    scripts/public-record.py --sources website/data/record-sources.json --out website/data/record.json

Reads each public repository's pull requests and the factory's own comments through `gh api`, and
writes one entry per month: the newest replaces the entry of the same month, older ones stay. A
figure that cannot be read is null, which the page prints as "not measured", never 0.
What counts as an agreement, a wrong call or an outcome follows internal/factory/evidence: a new counting
rule starts with an example in internal/factory/evidence/testdata/examples.json, which the tests of both
read. This script sees no policy versions and restarts no count: its numbers are about people, not promotion.
GH names another gh; TODAY (YYYY-MM-DD) overrides the clock.
"""
import argparse
import concurrent.futures
import datetime
import json
import math
import os
import re
import statistics
import subprocess
import sys

# A comment can quote an agent, so each of these reads the factory's own marker only: the comment's last line.
END = re.compile(r"^<!-- agent-factory scope=(?P<task>\S+) event=end-(?P<phase>[a-z_]+)(?:-(?P<runs>\d+))?\b[^\n]*-->\s*\Z", re.M)
STATUS = re.compile(r"\AFactory status · .*^<!-- agent-factory issue-status -->(?:\n<!-- agent-factory issue-status-owner [^\n]*-->)?\s*\Z",
                    re.M | re.S)
WORKFLOW = re.compile(r"^Workflow: ([a-z0-9-]+)( · stepped up after)?", re.M)  # the one the task runs now
# The comments that name the workflow a task started in: the one that chose it, or the step-up out of it.
STARTED = re.compile(r"\A(?:Agent factory: this task runs the workflow|Maku stepped this task up from) `([a-z0-9-]+)`.*"
                     r"^<!-- agent-factory scope=(\S+) event=profile-(?:chosen|escalated)-\d+ -->\s*\Z", re.M | re.S)
PULL = re.compile(r"^PR: \[?#(\d+)", re.M)
MIN_TASKS = 10  # a median needs as many priced tasks, an average of runs as many tasks
SPENT = re.compile(r"^Spent: (at least )?\$([0-9]+(?:\.[0-9]+)?) \(", re.M)
UNPRICED = re.compile(r"^Spent: [0-9.]+ ?[kM]? tokens", re.M)
RECORD = re.compile(r"^<!-- agent-factory-decision head=([0-9a-f]+) class=([a-z0-9-]+) decision=([a-z_]+):([a-z_]+)", re.M)
# The decisions of a policy that would have merged the commit: in shadow, or live.
WOULD_MERGE = (("shadow", "shadow_would_arm"), ("arm", "armed"))
# The comment that judged a pull request before the decision records.
WOULD_ARM = re.compile(r"^<!-- agent-factory scope=[^ ]* event=would-arm-[0-9]+ head=([0-9a-f]+)", re.M)
WOULD_CLASS = re.compile(r"would auto-merge: `([a-z0-9-]+)`")
# As revertLine in internal/factory/evidence: scripts/testdata/reverts/bodies.json holds the cases of both.
REVERT_LINE = re.compile(r"^ *Reverts ([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)#([0-9]+)", re.M)
VERDICT = re.compile(r"^<!-- agent-factory scope=[^ ]* event=monitor-[0-9]+ verdict=([a-z]+)", re.M)
REVERT_OF = "factory/revert-of:#"
FOLLOW_UP_OF = "factory/follow-up-of:#"
REGRESSION = "factory/monitor:regression"
MERGED = "factory/merged:"
AUTO = "factory/auto-merged:"
APPROVED = "factory/approved-merge"
# A rate under this many decisions has a worst case too wide to mean anything (evidence.RateMinimum).
RATE_MINIMUM = 5


def worst_case(wrong, n):
    """The one-sided 95% upper bound on an error rate (evidence.UpperBound), None when n is too few."""
    if n < RATE_MINIMUM:
        return None
    lo, hi = 0.0, 1.0
    for _ in range(60):
        p = (lo + hi) / 2
        if sum(math.comb(n, i) * p**i * (1 - p) ** (n - i) for i in range(wrong + 1)) > 0.05:
            lo = p
        else:
            hi = p
    return round(hi, 6)


def gh(path):
    out = subprocess.run([os.environ.get("GH", "gh"), "api", "--paginate", path],
                         capture_output=True, text=True, check=False)
    if out.returncode != 0:
        raise SystemExit(f"gh api {path}: {out.stderr.strip()}")
    # --paginate prints one JSON array per page, back to back.
    items, text, dec = [], out.stdout.strip(), json.JSONDecoder()
    while text:
        page, end = dec.raw_decode(text)
        items += page if isinstance(page, list) else [page]
        text = text[end:].lstrip()
    return items


def late_edits(repo, numbers, src):
    """The merged pull requests among numbers whose body somebody other than a maintainer or the merger App
    edited after the merge (evidence.DropLateEdits, without its check that a maintainer can still write, which
    only a writer may ask). A list of pull requests does not date an edit, so GraphQL does."""
    late = set()
    for i in range(0, len(numbers), 50):
        fields = " ".join(f"p{n}: pullRequest(number: {n}) {{ mergedAt lastEditedAt editor {{ __typename login }} }}"
                          for n in numbers[i:i + 50])
        owner, name = repo.split("/")
        cmd = [os.environ.get("GH", "gh"), "api", "graphql", "-f",
               f'query=query {{ repository(owner: "{owner}", name: "{name}") {{ {fields} }} }}']
        out = subprocess.run(cmd, capture_output=True, text=True, check=False)
        if out.returncode != 0:
            raise SystemExit(f"gh api graphql, the edits of {repo}: {out.stderr.strip()}")
        for key, p in json.loads(out.stdout)["data"]["repository"].items():
            editor = p["editor"] or {"__typename": "", "login": ""}
            login = editor["login"] + ("[bot]" if editor["__typename"] == "Bot" else "")
            trusted = {name.lower() for name in [src["merger"], *src["maintainers"]]}
            if p["lastEditedAt"] and p["lastEditedAt"] > p["mergedAt"] and login.lower() not in trusted:
                late.add(int(key[1:]))
    return late


def labels(pr):
    return [label["name"] for label in pr["labels"]]


def auto_merged(p):
    """The policies under which Maku merged p itself."""
    return [name[len(AUTO):] for name in labels(p) if name.startswith(AUTO)]


def newest_records(bodies):
    """The judged head and the decision by policy: the newest decision record of each policy, the last of several in
    one comment (one that says a person approved is not the gate's), else the newest would-arm comment."""
    newest = {}
    for body in reversed(bodies):
        for head, policy, kind, reason in reversed(RECORD.findall(body)):
            if reason != "maintainer_approved":
                newest.setdefault(policy, (head, (kind, reason)))
    for body in reversed(bodies):
        would = WOULD_ARM.search(body)
        if would:
            policy = WOULD_CLASS.search(body)
            if policy:
                newest.setdefault(policy[1], (would[1], WOULD_MERGE[0]))
            break
    return newest


def judgements(p, bodies):
    """The judged head by policy, for a merged pull request (evidence.Shadow). Not the policies under which Maku
    merged p itself."""
    auto = auto_merged(p)
    return {policy: head for policy, (head, decision) in newest_records(bodies).items()
            if decision == WOULD_MERGE[0] and policy not in auto}


def wrong_calls(p, bodies, reviews, reverted, bad, src):
    """The policies whose decision on p was a wrong call (evidence.wrongCalls, the one place with the rule): a
    maintainer requested changes on a commit the policy would have merged, or the merge of that commit was reverted,
    or the merge it made alone went wrong in any way."""
    maintainers = {name.lower() for name in src["maintainers"]}
    asked = {r["commit_id"] for r in reviews if r["state"] == "CHANGES_REQUESTED" and r["user"]
             and r["user"].get("login", "").lower() in maintainers}
    wrong = {policy for body in bodies for head, policy, kind, reason in RECORD.findall(body)
             if (kind, reason) in WOULD_MERGE and head in asked}
    if p["merged_at"] and bad:
        wrong.update(auto_merged(p))
    if p["merged_at"] and reverted:
        wrong.update(policy for policy, (head, decision) in newest_records(bodies).items()
                     if decision in WOULD_MERGE and head == p["head"]["sha"])
    return wrong


def judged_ready(p, bodies):
    """Whether Maku would have merged the very commit that was merged (evidence.judgedReady)."""
    body = "\n".join(bodies)
    heads = [head for head, _, kind, reason in RECORD.findall(body)
             if (kind, reason) in WOULD_MERGE]
    return p["head"]["sha"] in heads + WOULD_ARM.findall(body)


def by_person(repo, p, reviews):
    """Who decided the merge of p: "person", a person merged it; "approved", Maku merged the very commit a person had
    approved; "bot-approved", a bot merged its own and a person had approved that commit before; None, nobody. A list
    of pull requests does not say who merged, so each one is read. Stops the run when GitHub names nobody and no
    person approved that commit: it is then neither a person's merge nor a bot's."""
    def approved():
        return any(r["state"] == "APPROVED" and r["user"] and r["user"]["type"] == "User" and r["commit_id"] == p["head"]["sha"]
                   and r["submitted_at"] <= p["merged_at"]
                   for r in reviews)

    if APPROVED in labels(p) or auto_merged(p):  # Maku merged it, so only an approval is a person's
        return "approved" if approved() else None
    path = f"repos/{repo}/pulls/{p['number']}"
    by = gh(path)[0].get("merged_by")
    if by and by["type"] == "User":
        return "person"
    if approved():
        return "bot-approved"
    if not by:
        raise SystemExit(f"gh api {path}: GitHub does not say who merged it")
    return None


def read(repo, src):
    if gh(f"repos/{repo}")[0]["private"]:
        raise SystemExit(f"{repo} is private: the record reads public repositories only")
    since = src["since"]
    with concurrent.futures.ThreadPoolExecutor(2) as pool:
        pulls = pool.submit(gh, f"repos/{repo}/pulls?state=all&sort=created&direction=desc&per_page=100")
        comments = pool.submit(gh, f"repos/{repo}/issues/comments?since={since}T00:00:00Z&per_page=100")
        pulls = [p for p in pulls.result() if p["created_at"][:10] >= since]
        own = [c for c in comments.result() if c["user"] and c["user"]["login"] == src["factory"]]
    by_number = {}
    for c in sorted(own, key=lambda c: (c["created_at"], c["id"])):
        by_number.setdefault(int(c["issue_url"].rsplit("/", 1)[1]), []).append(c["body"])
    judged, asked = [], []  # merged, and the ones a request for changes can judge, merged or not
    for p in pulls:
        bodies = by_number.get(p["number"], [])
        if p["merged_at"] and (auto_merged(p) or judgements(p, bodies) or judged_ready(p, bodies)):
            judged.append(p)
        elif any((kind, reason) in WOULD_MERGE for body in bodies for _, _, kind, reason in RECORD.findall(body)):
            asked.append(p)
    with concurrent.futures.ThreadPoolExecutor(8) as pool:
        reviews = dict(zip([p["number"] for p in judged + asked],
                           pool.map(lambda p: gh(f"repos/{repo}/pulls/{p['number']}/reviews?per_page=100"), judged + asked)))
        people = dict(zip([p["number"] for p in judged], pool.map(lambda p: by_person(repo, p, reviews[p["number"]]), judged)))
    late = late_edits(repo, [p["number"] for p in pulls if p["merged_at"] and titled_revert(p) and reverts(p.get("body"), repo)], src)
    return pulls, by_number, people, reviews, late


def titled_revert(p):
    return "revert" in p.get("title", "").lower()


def reverts(body, repo):
    """The pull requests a body reverts, on the line GitHub's Revert button writes."""
    return [int(n) for name, n in REVERT_LINE.findall(body or "") if name.lower() == repo.lower()]


def summarise(repo, pulls, by_number, people, reviews, late, src):
    prs = {p["number"]: p for p in pulls}
    written = [p for p in pulls if p["user"]["login"] == src["agents"]]
    drills = {n for n, p in prs.items() if "factory/drill" in labels(p)}
    reverted, drilled = set(), set()  # by a merged revert, and by an open or merged drill
    for p in pulls:
        if not (p["merged_at"] or p["state"] == "open"):
            continue
        targets = [int(name[len(REVERT_OF):]) for name in labels(p) if name.startswith(REVERT_OF)]
        if titled_revert(p) and p["number"] not in late:
            targets += reverts(p.get("body"), repo)
        if p["number"] in drills:
            drilled.update(targets)
        elif p["merged_at"]:
            reverted.update(targets)
    followed = {int(name[len(FOLLOW_UP_OF):]) for p in pulls if p["merged_at"]
                for name in labels(p) if name.startswith(FOLLOW_UP_OF)}
    policies = {}

    def row(policy):
        return policies.setdefault(policy, {"repository": repo, "policy": policy, "agreed": 0, "changed": 0,
                                            "undone": 0, "wrong": 0, "by_bot": 0, "unattended": 0, "quiet": 0, "bad": 0, "waiting": 0,
                                            "drills": 0, "reverted": 0})

    def outcome(n, p):
        """What became of a merge. healthy is posted when the watch ends; without it, nothing is quiet."""
        verdict = (VERDICT.findall("\n".join(by_number.get(n, []))) or [""])[-1]
        if n in reverted or n in followed or REGRESSION in labels(p) or verdict == "regression":
            return "bad"
        return "quiet" if verdict == "healthy" else "waiting"

    for n, p in prs.items():
        bodies, who = by_number.get(n, []), people.get(n)
        for policy in wrong_calls(p, bodies, reviews.get(n, []), n in reverted, outcome(n, p) == "bad", src):
            row(policy)["wrong"] += 1
        if not p["merged_at"]:
            continue
        for policy in auto_merged(p):
            r = row(policy)
            if n in drills or n in drilled:
                r["drills"] += 1
            elif not who:
                r["unattended"] += 1
                r["reverted"] += n in reverted
                r[outcome(n, p)] += 1
            elif n in reverted:
                r["undone"] += 1
        for policy, head in judgements(p, bodies).items():
            same = p["head"]["sha"] == head
            if who and (same or who != "bot-approved"):
                row(policy)["changed" if not same else "undone" if n in reverted else "agreed"] += 1
        # A bot's own merge, which nobody approved, of a commit Maku would have merged.
        if not who and not auto_merged(p) and APPROVED not in labels(p) and n not in drilled and judged_ready(p, bodies):
            for name in labels(p):
                if name.startswith(MERGED):
                    r = row(name[len(MERGED):])
                    r["by_bot"] += 1
                    r[outcome(n, p)] += 1
    for r in policies.values():
        against = r["changed"] + r["undone"]
        r["agreed_worst"] = worst_case(against, r["agreed"] + against)
        r["quiet_worst"] = worst_case(r["bad"], r["quiet"] + r["bad"])
    ends = []
    for n, bodies in by_number.items():
        closing = [b for b in bodies if END.search(b)]
        if n in prs or not closing:
            continue
        end, spent = END.search(closing[-1]), SPENT.search(closing[-1])
        status = next((b for b in reversed(bodies) if STATUS.search(b)), "")
        now, pull = WORKFLOW.search(status), PULL.search(status)
        # An issue can have had several tasks: only this one's comments say where it started.
        started = next((m[1] for b in bodies if (m := STARTED.search(b)) and m[2] == end["task"]), None)
        stepped = bool(now and now[2])
        pr = prs.get(int(pull[1])) if pull else None
        ends.append({"done": end["phase"] == "done", "usd": float(spent[2]) if spent else None,
                     "floor": bool(spent and spent[1]), "runs": int(end["runs"] or 0),
                     "stepped": stepped,
                     "workflow": started or (now[1] if now and not stepped else None), "merged": bool(pr and pr["merged_at"])})
    return {
        "repository": {"name": repo, "merged": sum(bool(p["merged_at"]) for p in written),
                       "closed": sum(p["state"] == "closed" and not p["merged_at"] for p in written),
                       "approved": sum(bool(p["merged_at"]) and (APPROVED in labels(p) or bool(auto_merged(p) and people[p["number"]]))
                                       for p in written)},
        "policies": [policies[k] for k in sorted(policies)],
        "ends": ends,
    }


def cost(ends):
    priced = [e for e in ends if e["usd"] is not None]
    done = [e["usd"] for e in priced if e["done"]]
    total = sum(e["usd"] for e in priced)
    return {
        "tasks": len(ends), "unpriced": len(ends) - len(priced), "at_least": sum(e["floor"] for e in priced),
        "median_finished_usd": round(statistics.median(done), 2) if done else None,
        "spent_usd": round(total, 2) if priced else None,
        "unfinished_share": round((total - sum(done)) / total, 3) if total else None,
    }


def workflows(ends):
    """One row per workflow, over the ended tasks that started in it and ran at least once: a step-up to a deeper
    workflow stays in the row of the one that needed it. The page prints a null figure as "too few to say"."""
    rows = []
    for name in sorted({e["workflow"] for e in ends if e["workflow"] and e["runs"]}):
        own = [e for e in ends if e["workflow"] == name and e["runs"]]
        usd = [e["usd"] for e in own if e["usd"] is not None]
        rows.append({"workflow": name, "tasks": len(own), "merged": sum(e["merged"] for e in own),
                     "stepped_up": sum(e["stepped"] for e in own),
                     "stepped_up_merged": sum(e["stepped"] and e["merged"] for e in own),
                     "priced": len(usd), "at_least": sum(e["floor"] for e in own),
                     "median_usd": round(statistics.median(usd), 2) if len(usd) >= MIN_TASKS else None,
                     "runs_after_first": round(statistics.fmean(e["runs"] - 1 for e in own), 1) if len(own) >= MIN_TASKS else None})
    return rows


def main():
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--sources", required=True)
    ap.add_argument("--out", required=True)
    args = ap.parse_args()
    with open(args.sources, encoding="utf-8") as f:
        src = json.load(f)
    today = os.environ.get("TODAY") or datetime.datetime.now(datetime.timezone.utc).date().isoformat()
    with concurrent.futures.ThreadPoolExecutor(4) as pool:
        data = list(pool.map(lambda r: read(r, src), src["repositories"]))
    parts = [summarise(r, *d, src) for r, d in zip(src["repositories"], data)]
    entry = {"month": today[:7], "collected": today, "since": src["since"],
             "repositories": [p["repository"] for p in parts],
             "policies": [r for p in parts for r in p["policies"]],
             "workflows": workflows([e for p in parts for e in p["ends"]]),
             # Their public comments do not say more: not even, for most, which pull request they made.
             "workflow_unknown": sum(e["workflow"] is None and e["runs"] > 0 for p in parts for e in p["ends"]),
             "cost": cost([e for p in parts for e in p["ends"]])}
    months = []
    if os.path.exists(args.out):
        with open(args.out, encoding="utf-8") as f:
            months = json.load(f)["months"]
    months = [entry] + [m for m in months if m["month"] != entry["month"]]
    with open(args.out, "w", encoding="utf-8") as f:
        json.dump({"months": months}, f, indent=2)
        f.write("\n")
    print(f"{args.out}: {entry['month']}, {len(parts)} repositories", file=sys.stderr)


if __name__ == "__main__":
    main()
