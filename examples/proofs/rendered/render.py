#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Render one side of a proof. Usage: render.py TREE OUT CACHE DIR...

Copy it to .github/scripts/ beside rendered_proof.py. Every file under each DIR of TREE is copied
to OUT as written, and a symbolic link as its target text in <path>.symlink: none is followed.
Each HelmRelease it fully understands is rendered into <its file>.helm-<its position>.yaml, and
OUT/rendered.txt lists the <namespace>/<name> whose every release was rendered. CACHE is shared by
both sides: the same inputs are rendered once.

A release is fully understood when spec.chart.spec names a chart, a version and a HelmRepository,
exactly one such repository with an http(s) URL is under the DIRs, and there is no chartRef,
valuesFrom, postRenderers or chart.spec.valuesFiles. Any other is left out, not rendered.
Exit 1: a file is not YAML, or helm failed. The message holds no value of the repository's.
"""
import hashlib
import json
import os
import pathlib
import re
import shutil
import subprocess
import sys

import yaml

import rendered_proof

NAME = re.compile(r"[a-z0-9]([a-z0-9.-]*[a-z0-9])?")


class Failed(Exception):
    pass


def copy(tree, out, directory):
    """Copy what is under tree/directory, following no link, a parent of directory included."""
    parts = pathlib.PurePosixPath(os.path.normpath(directory)).parts
    if os.path.isabs(directory) or ".." in parts:
        raise Failed(f"{directory}: not a directory of the repository")
    top = tree
    for part in parts:
        top = top / part
        if top.is_symlink():
            break
    if top.is_symlink() or top.is_file():
        found = [top]
    else:
        found = (p for p in rendered_proof.files(top) if ".git" not in p.relative_to(tree).parts)
    for path in found:
        target = out / path.relative_to(tree)
        target.parent.mkdir(parents=True, exist_ok=True)
        if path.is_symlink():
            pathlib.Path(f"{target}.symlink").write_text(os.readlink(path), encoding="utf-8", errors="surrogateescape")
        elif path.is_file():
            shutil.copyfile(path, target)


def mapping(value):
    return value if isinstance(value, dict) else {}


def named(value):
    return isinstance(value, str) and NAME.fullmatch(value) is not None


def argument(value):
    """Whether value is text that helm cannot take for a flag."""
    return isinstance(value, str) and value != "" and not value.startswith("-")


def understood(doc, repositories):
    """What helm needs to render the release doc, or None when it is not fully understood."""
    meta, spec = mapping(doc.get("metadata")), mapping(doc.get("spec"))
    chart = mapping(mapping(spec.get("chart")).get("spec"))
    source = mapping(chart.get("sourceRef"))
    name, namespace = meta.get("name"), meta.get("namespace")
    values = spec.get("values") or {}
    if (not str(doc.get("apiVersion")).startswith("helm.toolkit.fluxcd.io/")
            or {"chartRef", "valuesFrom", "postRenderers"} & set(spec) or "valuesFiles" in chart
            or not named(name) or not (namespace is None or named(namespace)) or not isinstance(values, dict)
            or not (argument(chart.get("chart")) and argument(chart.get("version")))
            or source.get("kind") != "HelmRepository"):
        return None
    wanted = source.get("namespace") or namespace
    matches = [r for r in repositories if mapping(r.get("metadata")).get("name") == source.get("name")
               and (not wanted or not mapping(r.get("metadata")).get("namespace")
                    or r["metadata"]["namespace"] == wanted)]
    url = mapping(matches[0].get("spec")).get("url") if len(matches) == 1 else None
    if not isinstance(url, str) or not url.startswith(("http://", "https://")):
        return None
    target = spec.get("targetNamespace")
    release = spec.get("releaseName") or (f"{target}-{name}" if target else name)
    if not (named(release) and (target is None or named(target))):
        return None
    return [release, target or namespace or "default", chart["chart"], chart["version"], url,
            yaml.safe_dump(values, sort_keys=True)]


def template(inputs, cache):
    """The cached output of helm for these inputs."""
    release, namespace, chart, version, url, values = inputs
    once = cache / (hashlib.sha256(json.dumps(inputs).encode()).hexdigest() + ".yaml")
    if not once.is_file():
        values_file = cache / "values.yaml"
        values_file.write_text(values, encoding="utf-8")
        run = subprocess.run(["helm", "template", release, chart, "--repo", url, "--version", version,
                              "--namespace", namespace, "--include-crds", "--values", str(values_file)],
                             capture_output=True, check=False)
        if run.returncode:  # helm's own message may quote the values
            raise Failed(f"helm template exited {run.returncode}; run it locally to read why")
        once.write_bytes(run.stdout)
    return once


def render(tree, out, cache, directories):
    out.mkdir(parents=True)
    cache.mkdir(parents=True, exist_ok=True)
    for directory in directories:
        copy(tree, out, directory)
    releases, repositories = [], []
    for path in sorted(p for p in rendered_proof.files(out) if p.suffix in (".yaml", ".yml")):
        try:
            found = list(rendered_proof.documents(path))
        except Exception as err:  # never the text: it may be a Secret's
            raise Failed(f"{path.relative_to(out)}: {type(err).__name__}") from None
        for position, doc in found:
            if not rendered_proof.is_object(doc):
                continue
            if doc["kind"] == "HelmRelease":
                releases.append((path, position, doc))
            elif doc["kind"] == "HelmRepository":
                repositories.append(doc)
    seen = {}
    for path, position, doc in releases:
        meta = mapping(doc.get("metadata"))
        key = f"{meta.get('namespace') or '-'}/{meta.get('name')}"
        inputs = understood(doc, repositories)
        seen[key] = seen.get(key, True) and inputs is not None
        if inputs is None:
            continue
        try:
            once = template(inputs, cache)
        except (Failed, OSError) as err:
            raise Failed(f"{path.relative_to(out)} (document {position}): {err}") from None
        with open(f"{path}.helm-{position}.yaml", "xb") as output:
            output.write(once.read_bytes())
    with open(out / "rendered.txt", "x", encoding="utf-8") as listed:
        listed.writelines(f"{key}\n" for key, every in seen.items() if every)


def main(argv):
    if len(argv) < 4:
        print(__doc__, file=sys.stderr)
        return 2
    try:
        render(pathlib.Path(argv[0]), pathlib.Path(argv[1]), pathlib.Path(argv[2]), argv[3:])
    except Failed as err:
        print(f"nothing is proven: {err}", file=sys.stderr)
        return 1
    except Exception as err:  # a traceback could quote a value
        print(f"nothing is proven: {type(err).__name__}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
