#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""What scripts/public-record.py counts for each example of a file in the shape of
internal/factory/evidence/testdata/examples.json: one JSON line [agreed, changed, wrong] per example, wrong null
when a history is unread. The examples are given to it in GitHub's shapes.

    python3 scripts/testdata/public-record-examples.py EXAMPLES [folded]

folded puts a pull request's decisions in one comment kept up to date, not in a comment each.
"""
import importlib.util
import json
import pathlib
import sys

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location("record", pathlib.Path(__file__).parent.parent / "public-record.py")
record = importlib.util.module_from_spec(spec)
spec.loader.exec_module(record)

SRC = {"agents": "agents[bot]", "factory": "factory[bot]", "merger": "merger[bot]", "maintainers": ["maintainer"], "since": "2026-10-01"}
WHO = {"merger": ("merger", "Bot"), "bot": ("renovate", "Bot"), "maintainer": ("maintainer", "User"), "someone": ("someone", "User"),
       "": ("factory", "Bot"),
       # Listed without write access: the record reads no permission, so its source list must not name such a person.
       "lapsed": ("lapsed", "User")}


def rest(name):
    login, kind = WHO[name]
    return {"login": login + ("[bot]" if kind == "Bot" else ""), "type": kind}


def actor(name):
    login, kind = WHO[name]
    return {"login": login, "__typename": kind}


def timeline(p, names):
    """The label events and the dismissals: a label no event of the example added is the merger App's."""
    events = p.get("events") or []
    first = [{"at": "2026-10-05T00:00:00Z", "label": n, "by": "merger"} for n in names if not any(e["label"].lower() == n.lower() for e in events)]
    nodes = [{"__typename": "UnlabeledEvent" if e.get("removed") else "LabeledEvent", "label": {"name": e["label"]}, "actor": actor(e["by"]), "createdAt": e["at"]}
             for e in first + events]
    nodes += [{"__typename": "ReviewDismissedEvent", "previousReviewState": "CHANGES_REQUESTED", "actor": actor(r["dismissed"]),
               "review": {"author": actor(r["by"]), "commit": {"oid": r["head"]}}} for r in p.get("requests") or [] if r.get("dismissed")]
    return {"pageInfo": {"hasPreviousPage": bool(p.get("cut"))}, "nodes": nodes}


def text(of):
    return f"Reverts o/r#{of}" if of else "x"


def marker(r, change=""):
    change = r.get("change") or change
    return "" if not r.get("decision") else (f"<!-- agent-factory-decision head={r['head']} class={r.get('policy') or 'docs'} "
                                             f"decision={r['decision']} files=1/0 at={r['at']}{' change=' + change if change else ''} proof=passed reviewer=x -->")


def patch(line):
    return [{"filename": "a.md", "status": "modified", "changes": 2, "patch": f"@@ -1 +1 @@\n-Old.\n+{line}"}]


# The change asked about, and another one, as GitHub lists them.
CHANGES = {"same": patch("New."), "other": patch("Better."), "": [{"filename": "a.md", "status": "modified"}]}


def edits(posted, r):
    """A comment's edit history, newest first: r's texts, then what the factory posted."""
    nodes = [{"editedAt": v["at"], "editor": {"login": "factory", "__typename": "Bot"} if v["by"] == "factory" else actor(v["by"]),
              "diff": None if v.get("gone") else marker(v, r.get("change"))} for v in r["texts"]]
    return {"lastEditedAt": nodes[0]["editedAt"], "editor": nodes[0]["editor"], "userContentEdits": {"nodes": nodes + [
        {"editedAt": r["at"], "editor": {"login": "factory", "__typename": "Bot"}, "diff": None if r.get("gone") else posted}]}}


def count(ex, folded):
    pulls, comments, reviews, merged, history, nodes = [], [], {}, {}, {}, {}
    closers, files = {}, {}
    fp = {"aaaa": record.fingerprint(CHANGES["same"])}
    for p in ex["pulls"]:
        for r in p.get("records") or []:
            r["change"] = fp.get(r.get("change"), r.get("change"))
        closers[p["number"]] = {"closed_by": rest(p["closer"]) if p.get("closer") else None}
        files[p["number"]] = CHANGES[p.get("change") or ""]
        n, names = p["number"], p.get("labels") or []
        pulls.append({"number": n, "user": {"login": "agents[bot]"}, "state": "open" if p.get("state") == "OPEN" else "closed", "closed_at": p.get("closed") or p.get("merged"),
                      "title": "x", "body": "", "created_at": "2026-10-05T00:00:00Z",
                      "merged_at": p.get("merged"), "head": {"sha": p["head"], "ref": "x"}, "labels": [{"name": name} for name in names]})
        for at in dict.fromkeys(r["at"] for r in p["records"]):
            by = [r for r in p["records"] if r["at"] == at]
            body = "\n\n".join(marker(r) for r in by)
            author = by[0].get("by") or "factory[bot]"
            if by[0].get("texts"):  # somebody edited it: a comment of its own, which nothing is folded into
                node = f"IC_{len(nodes)}"
                nodes[node] = edits(body, by[0])
                comments.append({"id": len(comments), "issue_url": f"https://api.github.com/repos/o/r/issues/{n}", "created_at": at, "node_id": node,
                                 "updated_at": by[0]["texts"][0]["at"], "user": {"login": author}, "body": marker(by[0]["texts"][0], by[0].get("change"))})
                if by[0].get("unreadable"):
                    del nodes[node]["userContentEdits"]
                continue
            if folded and comments and "node_id" not in comments[-1] and comments[-1]["issue_url"].endswith(f"/{n}") and comments[-1]["user"]["login"] == author:
                comments[-1]["body"] += "\n<!-- agent-factory scope=task event=decided-1 -->\n- next\n" + body
                continue
            comments.append({"id": len(comments), "issue_url": f"https://api.github.com/repos/o/r/issues/{n}", "created_at": at,
                             "user": {"login": author}, "body": body})
        comments += [{"id": len(comments) + i, "issue_url": f"https://api.github.com/repos/o/r/issues/{n}", "created_at": p["merged"],
                      "user": {"login": "factory[bot]"}, "body": f"x\n\n<!-- agent-factory scope=x event=follow-up-{later} -->"}
                     for i, later in enumerate(p.get("followUps") or [])]
        reviews[n] = [{"user": rest(r["by"]), "state": state, "commit_id": r["head"], "submitted_at": r["at"]}
                      for key, state in (("requests", "CHANGES_REQUESTED"), ("approvals", "APPROVED")) for r in p.get(key) or [] if not r.get("dismissed")]
        merged[n] = {"merged_by": rest(p["by"]) if p.get("by") else None}
        history[n] = {"mergedAt": p.get("merged"), "lastEditedAt": None, "editor": None, "timelineItems": timeline(p, names)}
    for i, c in enumerate(comments):  # nobody edited the others
        if "node_id" not in c:
            c["node_id"] = f"IC_unedited_{i}"
            nodes[c["node_id"]] = {"lastEditedAt": None, "editor": None}
    for r in ex.get("reverts") or []:
        n, names = r["number"], (["factory/drill"] if r.get("drill") else []) + (r.get("labels") or [])
        pulls.append({"number": n, "user": {"login": "maintainer"}, "state": "open" if r["state"] == "OPEN" else "closed", "title": "docs: x" if r.get("renamed") else 'Revert "x"',
                      "body": text(r.get("of")), "created_at": "2026-10-05T00:00:00Z", "merged_at": r.get("merged"), "head": {"sha": "ffff", "ref": "revert-1-x"},
                      "labels": [{"name": name} for name in names]})
        history[n] = {"mergedAt": r.get("merged"), "lastEditedAt": r.get("edited"), "editor": actor(r["editor"]) if r.get("editor") else None,
                      "timelineItems": timeline(r, names), "userContentEdits": {"nodes": [
                          {"editedAt": v["at"], "editor": actor(v["by"]), "diff": None if v.get("gone") else text(v.get("of"))} for v in r.get("texts") or []]}}

    def gh(path):
        path = path.removeprefix("repos/o/r").removeprefix("/").split("?")[0]
        if not path:
            return [{"private": False}]
        if path == "pulls":
            return pulls
        if path == "issues/comments":
            return comments
        n = int(path.split("/")[1])
        if path.startswith("issues/"):
            return [closers[n]]
        if path.endswith("/files"):
            return files[n]
        return reviews.get(n, []) if path.endswith("/reviews") else [merged.get(n, {"merged_by": rest("maintainer")})]

    record.gh, record.graphql = gh, lambda repo, numbers, fields: {n: history[n] for n in numbers}
    record.graphql_nodes = lambda ids, fields: {i: nodes[i] if "userContentEdits" in nodes[i] or fields == record.EDITOR else None for i in ids}
    policies = record.summarise("o/r", *record.read("o/r", SRC), SRC)["policies"]
    row = next((r for r in policies if r["policy"] == "docs"), {"agreed": 0, "changed": 0, "wrong": 0})
    return [row["agreed"], row["changed"], row["wrong"]]


if __name__ == "__main__":
    with open(sys.argv[1], encoding="utf-8") as f:
        for example in json.load(f):
            print(json.dumps(count(example, "folded" in sys.argv[2:])))
