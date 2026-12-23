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
import hashlib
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
# The record of a question to a maintainer about a merge a live policy would have made (correctness signals CS4).
AUDIT_SAMPLE = ("human", "audit_sample")
AUDITED = re.compile(r"^<!-- agent-factory-decision head=(?P<head>[0-9a-f]+) class=(?P<policy>[a-z0-9-]+) decision=human:audit_sample "
                     r"(?:.* change=(?P<change>[0-9a-f]+) )?.*$", re.M)
# The comment that judged a pull request before the decision records.
WOULD_ARM = re.compile(r"^<!-- agent-factory scope=[^ ]* event=would-arm-[0-9]+ head=([0-9a-f]+)", re.M)
WOULD_CLASS = re.compile(r"would auto-merge: `([a-z0-9-]+)`")
# As revertLine in internal/factory/evidence: scripts/testdata/reverts/bodies.json holds the cases of both.
REVERT_LINE = re.compile(r"^ *Reverts ([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)#([0-9]+)", re.M)
VERDICT = re.compile(r"^<!-- agent-factory scope=[^ ]* event=monitor-[0-9]+ verdict=([a-z]+)", re.M)
# The factory's comment on a merge that names a later fix of it (evidence.NarratedFollowUps).
FOLLOW_UP = re.compile(r"^<!-- agent-factory scope=[^ ]* event=follow-up-([0-9]+) -->", re.M)
REVERT_OF = "factory/revert-of:#"
FOLLOW_UP_OF = "factory/follow-up-of:#"
REGRESSION = "factory/monitor:regression"
MERGED = "factory/merged:"
AUTO = "factory/auto-merged:"
APPROVED = "factory/approved-merge"
WRONG = "factory/wrong"
# How long any removal of factory/wrong stands before it ends the call (evidence.WrongRemovalEnds).
REMOVAL_ENDS = datetime.timedelta(hours=2)
DRILL = "factory/drill"
AUDIT = "factory/audit:"
# How long after its label the comment of an audit may come (evidence.AuditRecordWithin).
RECORD_WITHIN = datetime.timedelta(minutes=10)
# GitHub lists no file past this many (forge's filesCap).
FILES_CAP = 3000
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


def trusted(src):
    """Who may add, remove or excuse a wrong call. The source list must hold only people with write access, which this
    script cannot read: for one listed without it, their own label counts here though not in the factory, and their
    removal of a label is final."""
    return {name.lower() for name in [src["merger"], *src["maintainers"]]}


def login(actor):
    """A GraphQL actor's login as REST writes it, "" for an account that is gone."""
    return "" if not actor else (actor["login"] + ("[bot]" if actor["__typename"] == "Bot" else "")).lower()


HISTORY = """number mergedAt lastEditedAt editor { __typename login }
timelineItems(last: 100, itemTypes: [LABELED_EVENT, UNLABELED_EVENT, REVIEW_DISMISSED_EVENT]) { pageInfo { hasPreviousPage } nodes { __typename
  ... on LabeledEvent { createdAt label { name } actor { __typename login } }
  ... on UnlabeledEvent { createdAt label { name } actor { __typename login } }
  ... on ReviewDismissedEvent { previousReviewState actor { __typename login } review { author { __typename login } commit { oid } } } } }"""
EDITS = " userContentEdits(first: 100) { nodes { editedAt diff editor { __typename login } } }"
EDITOR = "lastEditedAt editor { __typename login }"


def graphql(repo, numbers, fields):
    out = {}
    for i in range(0, len(numbers), 50):
        query = " ".join(f"p{n}: pullRequest(number: {n}) {{ {fields} }}" for n in numbers[i:i + 50])
        owner, name = repo.split("/")
        cmd = [os.environ.get("GH", "gh"), "api", "graphql", "-f",
               f'query=query {{ repository(owner: "{owner}", name: "{name}") {{ {query} }} }}']
        run = subprocess.run(cmd, capture_output=True, text=True, check=False)
        if run.returncode != 0:
            raise SystemExit(f"gh api graphql, the history of {repo}: {run.stderr.strip()}")
        out.update({int(key[1:]): p for key, p in json.loads(run.stdout)["data"]["repository"].items()})
    return out


def graphql_nodes(ids, fields):
    """The comments of these GraphQL ids; None for one GitHub cannot say anything about."""
    out = {}
    for i in range(0, len(ids), 50):
        batch = ids[i:i + 50]
        query = " ".join(f"c{k}: node(id: {json.dumps(node)}) {{ ... on IssueComment {{ {fields} }} }}" for k, node in enumerate(batch))
        run = subprocess.run([os.environ.get("GH", "gh"), "api", "graphql", "-f", f"query=query {{ {query} }}"],
                             capture_output=True, text=True, check=False)
        try:
            data = json.loads(run.stdout).get("data") or {}
        except ValueError:
            data = {}
        out.update({node: data.get(f"c{k}") for k, node in enumerate(batch)})
    return out


def settle_comments(own, src):
    """Makes each of the factory's comments read as the factory last wrote it (evidence.SettleComments): anyone who
    can write can edit one. Returns the numbers of the issues and pull requests with one that cannot be read; its text
    is then empty. Only a comment edited by somebody else has its edits read."""
    factory, unread = src["factory"].lower(), set()
    # REST names no editor, and its times miss an edit in the second of the post.
    editors = graphql_nodes([c["node_id"] for c in own], EDITOR)
    others = []
    for c in own:
        last = editors[c["node_id"]]
        if last is None or last["lastEditedAt"] and login(last["editor"]) != factory:
            others.append(c)
    edits = graphql_nodes([c["node_id"] for c in others], EDITS)
    for c in others:
        texts = sorted((edits[c["node_id"]] or {"userContentEdits": {"nodes": []}})["userContentEdits"]["nodes"],
                       key=lambda e: e["editedAt"], reverse=True)
        text = next((e["diff"] for e in texts if login(e["editor"]) == factory), None)
        c["body"] = text or ""
        if text is None:
            unread.add(int(c["issue_url"].rsplit("/", 1)[1]))
            c["unread"] = True
    return unread


def wrong_stands(events, trust, factory, now):
    """Whether factory/wrong counts, and whether a removal ended it (evidence.WrongStands). events are its own,
    oldest first. A trusted addition makes the call; it ends on a removal by somebody trusted or by the factory,
    or by anybody when no addition followed within REMOVAL_ENDS."""
    def at(e):
        return datetime.datetime.fromisoformat(e["createdAt"].replace("Z", "+00:00"))

    stands = taken_back = False
    for i, e in enumerate(events):
        removed = e["__typename"] == "UnlabeledEvent"
        by = login(e["actor"])
        counts = by in trust
        if removed and not counts:
            added = next((at(n) for n in events[i + 1:] if n["__typename"] == "LabeledEvent"), now)
            counts = by == factory or added - at(e) >= REMOVAL_ENDS
        if counts:
            stands = not removed
            taken_back = taken_back or removed
    return stands, taken_back


def when(stamp):
    return datetime.datetime.fromisoformat(stamp.replace("Z", "+00:00"))


def factory_label(name):
    """name as the factory reads it (config.Repository.FactoryLabel): GitHub compares label names without case and keeps
    the spelling a label was created with. A policy's name is in lower case, as the records write it."""
    return name.lower() if name.lower().startswith("factory/") else name


def settle_labels(now, events, cut, trust, factory, today):
    """The labels as maintainers and the merger App left them, whoever touched them since (evidence.settleLabels)."""
    # factory/wrong has its own rule, and GitHub compares label names without case.
    wrong_on = any(n.lower() == WRONG for n in now)
    wrong_events = [e for e in events if e["__typename"] != "ReviewDismissedEvent" and e["label"]["name"].lower() == WRONG]
    now = [n for n in now if n.lower() != WRONG]
    events = [e for e in events if e not in wrong_events]
    names = [n for n in now if not n.startswith("factory/")]
    said = {}
    for e in events:
        if e["__typename"] != "ReviewDismissedEvent" and login(e["actor"]) in trust:
            said[e["label"]["name"]] = e["__typename"] == "LabeledEvent"
    # A cut history keeps a report that is on now.
    stands, taken_back = wrong_stands(wrong_events, trust, factory, today)
    if stands or cut and not taken_back and wrong_on:
        names.append(WRONG)
    for name in dict.fromkeys([n for n in now if n.startswith("factory/")] + list(said)):
        if said.get(name, cut and name not in (DRILL, APPROVED)):
            names.append(name)
    return names


def settle(repo, pulls, src):
    """Makes each pull request read as maintainers and the merger App left it, as internal/factory/evidence/trust.go
    does: only they can add, remove or excuse a wrong call. It has no check that a maintainer can still write, which
    only a writer may ask. Sets the labels, the body of a revert, the requests for changes somebody else dismissed
    ("dismissed", by author and commit), and "unread" when GitHub cannot say."""
    trust = trusted(src)
    now = datetime.datetime.now(datetime.timezone.utc)
    history = graphql(repo, [p["number"] for p in pulls], HISTORY)
    late = []
    for p in pulls:
        h = history[p["number"]]
        events, cut = h["timelineItems"]["nodes"], h["timelineItems"]["pageInfo"]["hasPreviousPage"]
        events = [e if e["__typename"] == "ReviewDismissedEvent" else {**e, "label": {"name": factory_label(e["label"]["name"])}}
                  for e in events]
        p["labels_now"] = [factory_label(name) for name in labels(p)]
        p["labels"] = [{"name": n} for n in settle_labels(p["labels_now"], events, cut, trust, src["factory"].lower(), now)]
        p["unread"], p["dismissed"] = cut, []
        p["events"] = [e for e in events if e["__typename"] != "ReviewDismissedEvent"]
        for e in events:
            if e["__typename"] != "ReviewDismissedEvent" or e["previousReviewState"] != "CHANGES_REQUESTED" or login(e["actor"]) in trust:
                continue
            if e["review"] and e["review"]["commit"]:
                p["dismissed"].append((login(e["review"]["author"]), e["review"]["commit"]["oid"]))
            else:
                p["unread"] = True
        p["may_revert"] = may_revert(repo, p)  # before its text is replaced
        if (p["may_revert"] and h["mergedAt"] and h["lastEditedAt"] and h["lastEditedAt"] > h["mergedAt"]
                and login(h["editor"]) not in trust):
            late.append(p)
    edits = graphql(repo, [p["number"] for p in late], "mergedAt" + EDITS)
    for p in late:
        h = edits[p["number"]]
        texts = sorted(h["userContentEdits"]["nodes"], key=lambda e: e["editedAt"], reverse=True)
        text = next((e["diff"] for e in texts if e["editedAt"] <= h["mergedAt"] or login(e["editor"]) in trust), None)
        p["body"], p["unread"] = text or "", p["unread"] or text is None


def labels(pr):
    return [label["name"] for label in pr["labels"]]


def auto_merged(p):
    """The policies under which Maku merged p itself."""
    return [name[len(AUTO):] for name in labels(p) if name.startswith(AUTO)]


def asked_audit(p, src):
    """The policy whose question p carries, when it was asked, and whether Maku asked (evidence.AskedAudit)."""
    trust, policy, at, by_merger = trusted(src), None, None, False
    last = {e["label"]["name"]: login(e["actor"]) for e in p["events"] if e["__typename"] == "LabeledEvent"}
    for e in p["events"]:
        name = e["label"]["name"]
        if e["__typename"] != "LabeledEvent" or not name.startswith(AUDIT):
            continue
        by = login(e["actor"])
        merger = by == src["merger"].lower()
        hand = not policy and name in p["labels_now"] and last[name] in trust
        if by in trust and (merger or hand):
            policy, at, by_merger = name[len(AUDIT):], e["createdAt"], merger
            if merger:
                break
    return policy, at, by_merger


def audit_records(policy, comments, asked):
    """(head, change) of each record of the question, oldest first, from the factory's comments as
    (created_at, body, unread). None at all when the first may be missing (evidence.AuditRecords)."""
    out = []
    for created, body, unread in comments:
        if unread and not out and when(created) >= when(asked):
            return []
        for m in AUDITED.finditer(body):
            if m["policy"] != policy:
                continue
            if not out and when(created) > when(asked) + RECORD_WITHIN:
                return []
            out.append((m["head"], m["change"] or ""))
    return out


def go_quote(text):
    """text as Go's %q writes it."""
    short = {'"': '\\"', "\\": "\\\\", "\a": "\\a", "\b": "\\b", "\f": "\\f", "\n": "\\n", "\r": "\\r", "\t": "\\t", "\v": "\\v"}
    out = []
    for c in text:
        if c in short:
            out.append(short[c])
        elif c.isprintable():
            out.append(c)
        elif ord(c) < 0x80:
            out.append(f"\\x{ord(c):02x}")
        elif ord(c) < 0x10000:
            out.append(f"\\u{ord(c):04x}")
        else:
            out.append(f"\\U{ord(c):08x}")
    return '"' + "".join(out) + '"'


def fingerprint(files):
    """forge.Fingerprint of GitHub's file list: the lines each patch adds and removes, "" for a change not shown whole."""
    if not files or len(files) >= FILES_CAP:
        return ""
    digest = hashlib.sha256()
    for f in sorted(files, key=lambda f: f["filename"]):
        patch, status = f.get("patch") or "", f["status"]
        if not patch and (status not in ("renamed", "copied", "added") or f.get("changes", 0) > 0):
            return ""
        lines, changed = [], False
        for line in patch.split("\n"):
            changed = line.startswith(("+", "-")) or changed and line.startswith("\\")
            if changed:
                lines.append(line)
        fields = [go_quote(f["filename"]), go_quote(f.get("previous_filename") or ""), go_quote(status),
                  "[" + " ".join(map(go_quote, lines)) + "]"]
        digest.update((" ".join(fields) + "\n").encode())
    return digest.hexdigest()[:32]


def answer_audit(repo, p, records, src):
    """"agreed", "changed" or None: what the end of an audited pull request says, factory/wrong aside
    (evidence.AnswerAudit)."""
    path = f"repos/{repo}/pulls/{p['number']}" if p["merged_at"] else f"repos/{repo}/issues/{p['number']}"
    user = gh(path)[0].get("merged_by" if p["merged_at"] else "closed_by")
    by = user["login"].lower() if user else ""
    if by not in trusted(src) or not p["merged_at"] and by == src["merger"].lower():
        return None
    if not p["merged_at"]:
        return "changed"
    if not records:
        return None
    head, asked_change = records[0]
    if p["head"]["sha"] == head:
        return "agreed"
    change = fingerprint(gh(f"repos/{repo}/pulls/{p['number']}/files?per_page=100"))
    if not change or not asked_change:
        return None
    if change != asked_change:
        return "changed"
    return "agreed" if (p["head"]["sha"], change) in records[1:] else None


def merged_by(repo, p):
    """Who merged p, lower-cased, "" when GitHub names nobody."""
    user = gh(f"repos/{repo}/pulls/{p['number']}")[0].get("merged_by")
    return user["login"].lower() if user else ""


def audit_of(repo, p, comments, src):
    """p's audit, once it ended: None, or its policy, records, answer, and whether a wrong call was taken back."""
    if not (p["merged_at"] or p["state"] == "closed"):
        return None
    policy, asked, by_merger = asked_audit(p, src)
    if not policy:
        return None
    records = audit_records(policy, comments, asked)
    result = answer_audit(repo, p, records, src)
    events = [e for e in p["events"] if e["label"]["name"].lower() == WRONG]
    stands, _ = wrong_stands(events, trusted(src), src["factory"].lower(), datetime.datetime.now(datetime.timezone.utc))
    ended = p["merged_at"] or p.get("closed_at")
    once = any(e["__typename"] == "LabeledEvent" and login(e["actor"]) in trusted(src) and ended and when(e["createdAt"]) >= when(ended)
               for e in events)
    def excused():  # a surviving question, however late, is about the very change that merged
        about = [m for _, body, _ in comments for m in AUDITED.finditer(body) if m["policy"] == policy]
        if any(m["head"] == p["head"]["sha"] for m in about):  # Maku asks again only when the change is the same
            return True
        asked = {m["change"] for m in about if m["change"]}
        return bool(asked) and fingerprint(gh(f"repos/{repo}/pulls/{p['number']}/files?per_page=100")) in asked

    return {"policy": policy, "records": records, "changed": result == "changed" and (stands or not once),
            "agreed": result == "agreed", "by_merger": by_merger,
            # Maku's question is gone, and a record could change the answer (evidence.ShadowTally.audit).
            "gone": bool(not records and by_merger and p["merged_at"] and WRONG not in labels(p) and not (once and not stands)
                         and merged_by(repo, p) in trusted(src) and not excused())}


def newest_records(bodies):
    """The judged head and the decision by policy: the newest decision record of each policy, the last of several in
    one comment (one that says a person approved is not the gate's), else the newest would-arm comment."""
    newest = {}
    for body in reversed(bodies):
        for head, policy, kind, reason in reversed(RECORD.findall(body)):
            if reason != "maintainer_approved":
                newest.setdefault(policy, (head, (kind, reason)))
    for body in reversed(bodies):
        would = WOULD_ARM.findall(body)
        if would:
            policy = WOULD_CLASS.search(body)
            if policy:
                newest.setdefault(policy[1], (would[-1], WOULD_MERGE[0]))
            break
    return newest


def judgements(p, bodies):
    """The judged head by policy, for a merged pull request (evidence.Shadow). Not the policies under which Maku
    merged p alone."""
    auto = [] if APPROVED in labels(p) else auto_merged(p)
    return {policy: head for policy, (head, decision) in newest_records(bodies).items()
            if decision == WOULD_MERGE[0] and policy not in auto}


def asked_on(p, reviews, src):
    """The commits of p a maintainer requested changes on: a dismissal by anybody else withdraws none."""
    maintainers = {name.lower() for name in src["maintainers"]}
    return {r["commit_id"] for r in reviews if r["state"] == "CHANGES_REQUESTED" and r["user"]
            and r["user"]["login"].lower() in maintainers} | {commit for by, commit in p["dismissed"] if by in maintainers}


def wrong_calls(p, bodies, reviews, reverted, bad, src, audit):
    """The policies whose decision on p was a wrong call (evidence.wrongCalls, the one place with the rule): a
    maintainer requested changes on a commit the policy would have merged, or the merge of that commit was reverted,
    or the merge it made alone went wrong in any way."""
    asked = asked_on(p, reviews, src)
    wrong = {policy for body in bodies for head, policy, kind, reason in RECORD.findall(body)
             if (kind, reason) in WOULD_MERGE and head in asked}
    if p["merged_at"] and (bad or WRONG in labels(p)):
        wrong.update(auto_merged(p))
    if p["merged_at"] and (reverted or WRONG in labels(p)):
        wrong.update(policy for policy, (head, decision) in newest_records(bodies).items()
                     if decision in WOULD_MERGE and head == p["head"]["sha"])
        if audit and not audit["changed"]:
            wrong.add(audit["policy"])
    # A call on an audit stands however it ended.
    if audit and (audit["changed"] or WRONG in labels(p)):
        wrong.add(audit["policy"])
    return wrong


def judged_ready(p, bodies):
    """Whether Maku would have merged the very commit that was merged (evidence.judgedReady)."""
    body = "\n".join(bodies)
    heads = [head for head, _, kind, reason in RECORD.findall(body)
             if (kind, reason) in WOULD_MERGE]
    return p["head"]["sha"] in heads + WOULD_ARM.findall(body)


def by_person(repo, p, reviews, src):
    """Who decided the merge of p: "person", a maintainer merged it; "approved", Maku merged, and labelled so, the very
    commit a maintainer had approved; "bot-approved", a bot merged its own and a maintainer had approved that commit
    before; "other", someone had a say that is no decision on the policy: a merge by anybody else, or one Maku made
    alone though a maintainer had approved it; None, nobody. A list of pull requests does not say who merged, so each
    one is read. Stops the run when GitHub names nobody and no maintainer approved that commit."""
    maintainers = {name.lower() for name in src["maintainers"]}
    approved = any(r["state"] == "APPROVED" and r["user"] and r["user"]["login"].lower() in maintainers
                   and r["commit_id"] == p["head"]["sha"] and r["submitted_at"] <= p["merged_at"] for r in reviews)
    if auto_merged(p) and APPROVED not in labels(p):
        return "other" if approved else None
    path = f"repos/{repo}/pulls/{p['number']}"
    by = gh(path)[0].get("merged_by")
    if by and by["type"] == "User":
        return "person" if by["login"].lower() in maintainers else "other"
    if by["login"].lower() == src["merger"].lower() if by else APPROVED in labels(p):
        return None if not approved else "approved" if APPROVED in labels(p) else "other"
    if approved:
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
    settle(repo, pulls, src)
    unread = settle_comments(own, src)
    for p in pulls:
        p["unread_comment"] = p["number"] in unread
        p["unread"] |= p["unread_comment"]
    if unread:
        print(f"{repo}: somebody edited a comment of the factory on {', '.join(f'#{n}' for n in sorted(unread))}, and what the "
              "factory wrote is unread", file=sys.stderr)
    by_number, dated = {}, {}
    for c in sorted(own, key=lambda c: (c["created_at"], c["id"])):
        n = int(c["issue_url"].rsplit("/", 1)[1])
        by_number.setdefault(n, []).append(c["body"])
        dated.setdefault(n, []).append((c["created_at"], c["body"], c.get("unread", False)))
    judged, asked = [], []  # merged, and the ones a request for changes can judge, merged or not
    for p in pulls:
        bodies = by_number.get(p["number"], [])
        if p["merged_at"] and (auto_merged(p) or judgements(p, bodies) or judged_ready(p, bodies)):
            judged.append(p)
        elif any((kind, reason) in (*WOULD_MERGE, AUDIT_SAMPLE) for body in bodies for _, _, kind, reason in RECORD.findall(body)):
            asked.append(p)
    with concurrent.futures.ThreadPoolExecutor(8) as pool:
        reviews = dict(zip([p["number"] for p in judged + asked],
                           pool.map(lambda p: gh(f"repos/{repo}/pulls/{p['number']}/reviews?per_page=100"), judged + asked)))
        people = dict(zip([p["number"] for p in judged], pool.map(lambda p: by_person(repo, p, reviews[p["number"]], src), judged)))
    for p in judged + asked:  # a request on a commit GitHub no longer names may be a wrong call
        p["unread"] |= any(r["state"] == "CHANGES_REQUESTED" and not r["commit_id"] for r in reviews[p["number"]])
    audits = {p["number"]: a for p in pulls if (a := audit_of(repo, p, dated.get(p["number"], []), src))}
    return pulls, by_number, people, reviews, audits


def may_revert(repo, p):
    """Whether p may be a revert: by its title, its branch or its text, as the factory searches (forge.reverts). Anyone
    who can write changes the title and the text after the merge, but not the branch."""
    return "revert" in p.get("title", "").lower() or p["head"].get("ref", "").lower().startswith("revert") or bool(reverts(p.get("body"), repo))


def reverts(body, repo):
    """The pull requests a body reverts, on the line GitHub's Revert button writes."""
    return [int(n) for name, n in REVERT_LINE.findall(body or "") if name.lower() == repo.lower()]


def summarise(repo, pulls, by_number, people, reviews, audits, src):
    prs = {p["number"]: p for p in pulls}
    written = [p for p in pulls if p["user"]["login"] == src["agents"]]
    drills = {n for n, p in prs.items() if DRILL in labels(p)}
    reverted, drilled = set(), set()  # by a merged revert, and by an open or merged drill
    for p in pulls:
        if not (p["merged_at"] or p["state"] == "open"):
            continue
        targets = [int(name[len(REVERT_OF):]) for name in labels(p) if name.startswith(REVERT_OF)]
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
        if n in reverted or n in followed or REGRESSION in labels(p) or WRONG in labels(p) or verdict == "regression":
            return "bad"
        return "quiet" if verdict == "healthy" else "waiting"

    for n, p in prs.items():
        bodies, who = by_number.get(n, []), people.get(n)
        audit = audits.get(n)
        for policy in wrong_calls(p, bodies, reviews.get(n, []), n in reverted, outcome(n, p) == "bad", src, audit):
            row(policy)["wrong"] += 1
        if audit:
            r, head = row(audit["policy"]), audit["records"][0][0] if audit["records"] else None
            r.setdefault("audited", 0)  # an audited policy's row says how many of its merges a maintainer checked
            undone = p["merged_at"] and n in reverted or WRONG in labels(p)
            if p["unread_comment"] or not head:
                pass
            elif audit["changed"]:
                r["changed"] += 1
            elif undone:
                r["undone"] += 1
            elif p["merged_at"] and audit["agreed"]:
                r["agreed"] += 1
                r["audited"] += 1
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
        for policy, head in judgements(p, bodies).items():
            if p["unread_comment"] or audit and policy == audit["policy"]:
                continue
            same = p["head"]["sha"] == head
            if who in ("person", "approved") or who == "bot-approved" and same:
                asked = head in asked_on(p, reviews.get(n, []), src)
                row(policy)["undone" if n in reverted or same and (asked or WRONG in labels(p)) else "agreed" if same else "changed"] += 1
        # A bot's own merge, which nobody approved, of a commit Maku would have merged.
        if not who and not auto_merged(p) and APPROVED not in labels(p) and n not in drilled and judged_ready(p, bodies):
            for name in labels(p):
                if name.startswith(MERGED):
                    r = row(name[len(MERGED):])
                    r["by_bot"] += 1
                    r[outcome(n, p)] += 1
    unread = {n for n, p in prs.items() if p["unread"]}
    if unread:
        print(f"{repo}: who changed {', '.join(f'#{n}' for n in sorted(unread))}, or its text as it was merged, is unread: "
              "the wrong calls it may hide are not measured", file=sys.stderr)
    # A merged revert may hide any policy's wrong call, another pull request only those of a policy that judged it.
    for n in unread:
        asked = [name[len(AUDIT):] for name in labels(prs[n]) if name.startswith(AUDIT)]  # its question may be unread too
        for policy in auto_merged(prs[n]) + asked + [policy for body in by_number.get(n, []) for _, policy, kind, reason in RECORD.findall(body)
                                                     if (kind, reason) in (*WOULD_MERGE, AUDIT_SAMPLE)]:
            row(policy)["wrong"] = None
    # A question of Maku's that is gone may hide its answer.
    for a in audits.values():
        if a["gone"]:
            row(a["policy"])["wrong"] = None
    # Nor does a follow-up say it is one, when the removal of its label is unread (evidence.hidden).
    for n, p in prs.items():
        for later in {int(later) for body in by_number.get(n, []) for later in FOLLOW_UP.findall(body)} & unread:
            if p["merged_at"] and prs[later]["merged_at"] and f"{FOLLOW_UP_OF}{n}" not in labels(prs[later]):
                for policy in auto_merged(p):
                    row(policy)["wrong"] = None
    # An unread comment does not say which policy it is about.
    hides_all = any(prs[n]["unread_comment"] or prs[n]["merged_at"] and (prs[n]["may_revert"] or any(name.startswith(REVERT_OF) for name in labels(prs[n]))) for n in unread)
    for r in policies.values():
        if hides_all:
            r["wrong"] = None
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
