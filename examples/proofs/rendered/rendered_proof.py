#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Compare two directories of rendered manifests and write proof.json, version 1.

Usage: rendered_proof.py BASE_DIR HEAD_DIR --base SHA --head SHA [--out proof.json]

It reads every *.yaml under each directory and knows nothing about how they were rendered. A
directory also holds rendered.txt: one <namespace>/<name> per HelmRelease whose chart was rendered
into it, with - for a manifest that names no namespace. A HelmRelease, or an OCIRepository, whose
version moves without being rendered on both sides is listed as unseen, and so is every GitRepository.

These values change at every render, so they are blanked on both sides and never reported:
  - a webhook's caBundle;
  - an annotation starting with checksum/ (what it sums is compared itself);
  - a render timestamp, 2026-12-23-10-20-30, wherever it appears, a name included.
Any other random value is a change, and Maku's gate then asks a maintainer. So render a chart whose
inputs did not move once, and give both sides that output: rendered-proof.yaml does.

A change is a path, never its value, but for the few fields Maku can allow. Of a Secret, those are
its version labels only.
Exit 0: proof.json is written. Exit 1: a side is missing, empty or not YAML, so nothing is proven.
"""
import argparse
import json
import pathlib
import re
import sys

import yaml

MAX_BYTES, MAX_CHANGES, MAX_TEXT = 1 << 20, 2000, 1024
TIMESTAMP = re.compile(r"\d{4}-\d{2}-\d{2}-\d{2}-\d{2}-\d{2}")
VERSION_LABELS = {"app.kubernetes.io/version", "helm.sh/chart", "chart", "version"}
VERSION_LABEL = re.compile(
    r"(|spec\.template\.|spec\.jobTemplate\.|spec\.jobTemplate\.spec\.template\.)metadata\.labels\[([^\]]+)\]")
PLAIN_KEY = re.compile(r"[A-Za-z0-9_-]+")
KEYED = {"labels", "annotations", "matchLabels", "nodeSelector", "data", "stringData", "binaryData"}


class Unproven(Exception):
    """A side that cannot be compared: the job fails."""


class Loader(getattr(yaml, "CSafeLoader", yaml.SafeLoader)):
    """The safe loader, which alone refuses a plain "=": Prometheus' CRDs hold one."""


Loader.add_constructor("tag:yaml.org,2002:value", lambda _, node: node.value)


def scrub(node, key=""):
    """node without what changes at every render."""
    if isinstance(node, dict):
        return {k: "" if k == "caBundle" or key == "annotations" and str(k).startswith("checksum/")
                else scrub(v, k) for k, v in node.items()}
    if isinstance(node, list):
        return [scrub(v) for v in node]
    return TIMESTAMP.sub("<time>", node) if isinstance(node, str) else node


def identity(doc):
    meta = doc.get("metadata") or {}
    return "{}/{}/{}/{}".format(doc.get("apiVersion", "?"), doc["kind"], meta.get("namespace") or "-", meta.get("name", "?"))


def load(directory):
    """The objects of a directory by identity, each a list: two layers may render one object."""
    base = pathlib.Path(directory)
    objects = {}
    for path in sorted(p for p in base.rglob("*") if p.suffix in (".yaml", ".yml") and p.is_file()):
        try:
            docs = list(yaml.load_all(path.read_text(encoding="utf-8"), Loader=Loader))
        except Exception as err:  # PyYAML's constructors raise ValueError and KeyError too
            # Never the text, chained or not: it may be a Secret's.
            raise Unproven(f"{path}: {type(err).__name__}") from None
        for doc in docs:
            items = doc.get("items") or [] if isinstance(doc, dict) and doc.get("kind") == "List" else [doc]
            for item in items:
                if isinstance(item, dict) and item.get("kind"):
                    item = scrub(item)
                    objects.setdefault(identity(item), []).append(item)
    if not objects:
        raise Unproven(f"{directory}: no manifest was rendered")
    return objects


def rendered(directory):
    path = pathlib.Path(directory) / "rendered.txt"
    return set(path.read_text(encoding="utf-8").split()) if path.is_file() else set()


def text(value):
    return json.dumps(value, sort_keys=True, default=str)


def differences(old, new, path=""):
    """Every path where old and new differ, with both values: (path, old, new)."""
    if text(old) == text(new):
        return
    if isinstance(old, dict) and isinstance(new, dict):
        parent = path.rsplit(".", 1)[-1]
        for key in sorted(set(old) | set(new), key=str):
            name = str(key)
            if parent in KEYED or not PLAIN_KEY.fullmatch(name):
                name = f"[{name}]"
            else:
                name = f".{name}" if path else name
            yield from differences(old.get(key), new.get(key), path + name)
        return
    if isinstance(old, list) and isinstance(new, list) and len(old) == len(new):
        names = [[item.get("name") for item in side] if all(isinstance(i, dict) for i in side) else None for side in (old, new)]
        if names[0] == names[1]:  # the same named entries in the same order, or entries without names
            for a, b in zip(old, new):
                yield from differences(a, b, path + "[]")
            return
    yield (path + "[]" if isinstance(old, list) or isinstance(new, list) else path), old, new


def allowable(kind, path):
    """The fields whose values Maku's gate reads (versions): no other value leaves this script."""
    label = VERSION_LABEL.fullmatch(path)
    if kind == "Secret":
        return bool(label and label.group(1) == "" and label.group(2) in VERSION_LABELS)
    return (path.rsplit(".", 1)[-1] == "image" or bool(label and label.group(2) in VERSION_LABELS)
            or kind == "HelmRelease" and path == "spec.chart.spec.version"
            or kind == "OCIRepository" and path in ("spec.ref.tag", "spec.ref.digest"))


def compare(base, head):
    """The changes between two loaded sides, in order."""
    for key in sorted(set(base) | set(head)):
        old, new = base.get(key, []), head.get(key, [])
        if len(old) != len(new):
            yield {"object": key, "op": "added" if len(new) > len(old) else "removed"}
            continue
        seen = set()
        for a, b in zip(sorted(old, key=text), sorted(new, key=text)):
            for path, before, after in differences(a, b):
                change = {"object": key, "op": "changed", "field": path}
                if allowable(a["kind"], path) and isinstance(before, str) and isinstance(after, str):
                    change.update({"from": before, "to": after})
                if text(change) not in seen:
                    seen.add(text(change))
                    yield change


def unseen(changes, base, head, seen):
    """The sources whose version moved and whose content the render does not show."""
    used = set()
    for side in (base, head):
        sources = set()
        for key, docs in side.items():
            _, kind, namespace, name = key.rsplit("/", 3)
            ref = (docs[0].get("spec") or {}).get("chartRef") or {}
            if kind == "HelmRelease" and f"{namespace}/{name}" in seen and ref:
                sources.add((ref.get("kind"), ref.get("namespace") or namespace, ref.get("name")))
        used = sources if side is base else used & sources
    out = []
    for change in changes:
        _, kind, namespace, name = change["object"].rsplit("/", 3)
        path = change.get("field", "")
        moved = (kind == "GitRepository" and path.startswith("spec.ref")
                 or kind == "OCIRepository" and path.startswith("spec.ref") and (kind, namespace, name) not in used
                 or kind == "HelmRelease" and path == "spec.chart.spec.version" and f"{namespace}/{name}" not in seen)
        if moved and change["object"] not in out:
            out.append(change["object"])
    return out


def proof(base_dir, head_dir, base_sha, head_sha):
    base, head = load(base_dir), load(head_dir)
    changes = list(compare(base, head))
    report = {"version": 1, "head": head_sha, "base": base_sha, "truncated": False, "changes": changes,
              "unseen": unseen(changes, base, head, rendered(base_dir) & rendered(head_dir))}
    long = any(len(str(v).encode()) > MAX_TEXT for c in changes for v in c.values())
    if long or len(changes) > MAX_CHANGES or len(json.dumps(report).encode()) > MAX_BYTES:
        report.update({"truncated": True, "changes": [], "unseen": []})
    return report


def main(argv=None):
    parser = argparse.ArgumentParser(description="Compare two renders and write proof.json.")
    parser.add_argument("base_dir")
    parser.add_argument("head_dir")
    parser.add_argument("--base", required=True, help="the commit the base was rendered from")
    parser.add_argument("--head", required=True, help="the pull request's head commit")
    parser.add_argument("--out", default="proof.json")
    args = parser.parse_args(argv)
    try:
        report = proof(args.base_dir, args.head_dir, args.base, args.head)
    except Unproven as err:
        print(f"nothing is proven: {err}", file=sys.stderr)
        return 1
    pathlib.Path(args.out).write_text(json.dumps(report, indent=1) + "\n", encoding="utf-8")
    print(f"{len(report['changes'])} changes, {len(report['unseen'])} unseen sources, truncated: {report['truncated']}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
