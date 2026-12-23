#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Collects Maku's public record from GitHub's public data (docs/concepts/record.md).

    scripts/public-record.py --sources website/data/record-sources.json --out website/data/record.json

Reads each public repository's pull requests and the factory's own comments through `gh api`, and
writes one entry per month: the newest replaces the entry of the same month, older ones stay. A
figure that cannot be read is null, which the page prints as "not measured", never 0.
GH names another gh; TODAY (YYYY-MM-DD) overrides the clock.
"""
import argparse
import concurrent.futures
import datetime
import json
import os
import re
import statistics
import subprocess
import sys

MARK = re.compile(r"<!-- agent-factory .*?event=([a-z_-]+?)(?:-\d+)? ")
END = re.compile(r"event=end-([a-z_]+)")
SPENT = re.compile(r"^Spent: (at least )?\$([0-9]+(?:\.[0-9]+)?) \(", re.M)
UNPRICED = re.compile(r"^Spent: [0-9.]+ ?[kM]? tokens", re.M)
RECORD = re.compile(r"agent-factory-decision head=([0-9a-f]+) class=([a-z0-9-]+) decision=shadow:shadow_would_arm")
REVERT_OF = "factory/revert-of:#"
AUTO = "factory/auto-merged:"
APPROVED = "factory/approved-merge"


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


def labels(pr):
    return [label["name"] for label in pr["labels"]]


def auto_merged(p):
    """The policies under which Maku merged p itself."""
    return [name[len(AUTO):] for name in labels(p) if name.startswith(AUTO)]


def decided(p, body):
    """The judged head by policy, for a merged pull request Maku did not merge alone."""
    auto = auto_merged(p)
    return {policy: head for head, policy in RECORD.findall(body) if policy not in auto}


def by_person(repo, p):
    """Whether a person merged p, or approved the very commit that was merged, before it was. A list of pull requests
    does not say who merged, so each one is read. Stops the run when GitHub names nobody and no person
    approved that commit: it is then neither a person's merge nor a bot's."""
    def approved():
        return any(r["state"] == "APPROVED" and r["user"] and r["user"]["type"] == "User" and r["commit_id"] == p["head"]["sha"]
                   and r["submitted_at"] <= p["merged_at"]
                   for r in gh(f"repos/{repo}/pulls/{p['number']}/reviews?per_page=100"))

    if APPROVED in labels(p) or auto_merged(p):  # Maku merged it, so only an approval is a person's
        return approved()
    path = f"repos/{repo}/pulls/{p['number']}"
    by = gh(path)[0].get("merged_by")
    if by and by["type"] == "User" or approved():
        return True
    if not by:
        raise SystemExit(f"gh api {path}: GitHub does not say who merged it")
    return False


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
    judged = [p for p in pulls
              if p["merged_at"] and (auto_merged(p) or decided(p, "\n".join(by_number.get(p["number"], []))))]
    with concurrent.futures.ThreadPoolExecutor(8) as pool:
        people = dict(zip([p["number"] for p in judged], pool.map(lambda p: by_person(repo, p), judged)))
    return pulls, by_number, people


def summarise(repo, pulls, by_number, people, src):
    prs = {p["number"]: p for p in pulls}
    written = [p for p in pulls if p["user"]["login"] == src["agents"]]
    drills = {n for n, p in prs.items() if "factory/drill" in labels(p)}
    reverts = {}  # reverted pull request -> True when a drill reverted it
    for p in pulls:
        for name in labels(p):
            if name.startswith(REVERT_OF) and (p["merged_at"] or p["state"] == "open"):
                reverts[int(name[len(REVERT_OF):])] = p["number"] in drills
    policies = {}

    def row(policy):
        return policies.setdefault(policy, {"repository": repo, "policy": policy, "agreed": 0, "changed": 0,
                                            "by_bot": 0, "unattended": 0, "drills": 0, "reverted": 0})
    for n, p in prs.items():
        if not p["merged_at"]:
            continue
        for policy in auto_merged(p):
            r = row(policy)
            if n in drills or reverts.get(n) is True:
                r["drills"] += 1
            elif not people[n]:  # an approved one is in no column, not even "reverted"
                r["unattended"] += 1
                r["reverted"] += n in reverts
        for policy, head in decided(p, "\n".join(by_number.get(n, []))).items():
            same = p["head"]["sha"] == head
            if people[n]:
                row(policy)["agreed" if same else "changed"] += 1
            elif same and APPROVED not in labels(p) and not auto_merged(p):
                row(policy)["by_bot"] += 1
    ends = []
    for n, bodies in by_number.items():
        closing = [b for b in bodies if END.search(b)]
        if n in prs or not closing:
            continue
        body, spent = closing[-1], SPENT.search(closing[-1])
        ends.append({"done": END.search(body)[1] == "done", "usd": float(spent[2]) if spent else None,
                     "floor": bool(spent and spent[1])})
    return {
        "repository": {"name": repo, "merged": sum(bool(p["merged_at"]) for p in written),
                       "closed": sum(p["state"] == "closed" and not p["merged_at"] for p in written),
                       "approved": sum(bool(p["merged_at"]) and (APPROVED in labels(p) or bool(auto_merged(p)) and people[p["number"]])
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
