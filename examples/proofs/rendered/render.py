#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Render one side of a proof. Usage: render.py TREE OUT CACHE DIR...

Copy it to .github/scripts/ beside rendered_proof.py. Every file under each DIR of TREE is copied
to OUT as written, and a symbolic link as its target text in <path>.symlink: none is followed.
Each HelmRelease it fully understands is rendered into <its file>.helm-<its position>.yaml, and
OUT/rendered.txt lists the <namespace>/<name> whose every release was rendered. CACHE is shared by
both sides: the same inputs are rendered once.

A release is fully understood, and so rendered, when all of this holds:
  - it is a helm.toolkit.fluxcd.io/v2 HelmRelease whose spec.chart.spec names a chart, a version and
    a HelmRepository, and exactly one such repository with an http(s) URL is under the DIRs;
  - it has no chartRef, valuesFrom, postRenderers, chart.spec.valuesFile or chart.spec.valuesFiles;
  - neither it nor its repository is encrypted with SOPS;
  - neither its spec nor that URL holds "${", a Flux substitution;
  - nothing in a Kustomize or Flux Kustomization under the DIRs may change it or its repository (see
    below);
  - no release of the same name is left out, when either of the two names no namespace.
Any other is left out, not rendered.

Of a Kustomize Kustomization or Component, only the keys of KUSTOMIZE_HARMLESS, and labels that hold
pairs and include flags, are known to leave a spec alone. Of the spec of a Flux Kustomization, only
those of FLUX_HARMLESS, and components that are found under the DIRs. patches,
patchesStrategicMerge and patchesJson6902 are read: a patch leaves a release alone when its target,
or without one its body, names another kind or name. Every other key, and whatever cannot be read,
may change every release: a key of a patch entry or of its target, a body that is a list of objects
or of no known shape, a file that is missing. With a namePrefix or nameSuffix anywhere, a name no
longer tells releases apart. A linked Kustomization may change anything. Keys are compared without
regard to case, as Kustomize reads them. An empty value is ignored.

API_VERSIONS, in the environment, lists the APIs the cluster has, for charts that ask.
helm renders an upgrade, as Flux does for a release that already runs.
Exit 1: a .yaml, .yml or Kustomization file is not YAML, something read as YAML has a key twice in
one mapping, two files would land on one, or helm failed. The message holds no value
of the repository's.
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
# The patterns that Python and Kustomize (RE2) read alike; any other may match anything.
PLAIN_PATTERN = re.compile(r"[A-Za-z0-9._*+?|()^$-]*")
KUSTOMIZATIONS = ("kustomization.yaml", "kustomization.yml", "Kustomization")
# Keys that leave the spec of a HelmRelease and of a HelmRepository as written, lower case. Not
# images, which rewrites every containers[] and initContainers[] of a spec, values included.
KUSTOMIZE_HARMLESS = {
    "apiversion", "kind", "metadata", "resources", "bases", "components", "namespace", "nameprefix", "namesuffix",
    "configmapgenerator", "secretgenerator", "generatoroptions", "commonlabels", "commonannotations", "sortoptions",
    "buildmetadata"}
FLUX_HARMLESS = {
    "interval", "retryinterval", "timeout", "path", "sourceref", "prune", "deletionpolicy", "wait", "healthchecks",
    "healthcheckexprs", "dependson", "serviceaccountname", "kubeconfig", "suspend", "force", "targetnamespace",
    "nameprefix", "namesuffix", "commonmetadata", "decryption", "ignoremissingcomponents"}
PATCH_FIELDS = ("patches", "patchesstrategicmerge", "patchesjson6902")
TARGET_KEYS = {"group", "version", "kind", "name", "namespace", "labelselector", "annotationselector"}


class Failed(Exception):
    pass


def copy(tree, out, directory, copied):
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
        if not (path.is_symlink() or path.is_file()):
            continue
        target = out / (f"{path.relative_to(tree)}.symlink" if path.is_symlink() else path.relative_to(tree))
        if copied.setdefault(target, path) != path:  # a link "l" beside a file "l.symlink"
            raise Failed(f"{path.relative_to(tree)} and {copied[target].relative_to(tree)} would be one file")
        target.parent.mkdir(parents=True, exist_ok=True)
        if path.is_symlink():
            target.write_text(os.readlink(path), encoding="utf-8", errors="surrogateescape")
        else:
            shutil.copyfile(path, target)


def mapping(value):
    return value if isinstance(value, dict) else {}


def named(value):
    return isinstance(value, str) and NAME.fullmatch(value) is not None


def argument(value):
    """Whether value is text that helm cannot take for a flag."""
    return isinstance(value, str) and value != "" and not value.startswith("-")


def matches(pattern, value):
    """Whether Kustomize's anchored pattern may match value."""
    if not (isinstance(pattern, str) and PLAIN_PATTERN.fullmatch(pattern)):
        return True
    try:
        return re.fullmatch(pattern, value) is not None
    except re.error:
        return True


def lowered(value):
    """A mapping with its keys in lower case, or None when it is none, or one key is there in two
    spellings."""
    if not isinstance(value, dict):
        return None
    low = {str(key).lower(): item for key, item in value.items()}
    return low if len(low) == len(value) else None


def parsed(text):
    """The documents of an inline or a file's patch, or None when they cannot be read."""
    try:
        return [doc for doc in yaml.load_all(text, Loader=rendered_proof.Loader) if doc is not None]
    except rendered_proof.DuplicateKey:
        raise
    except Exception:  # unreadable means that it may reach anything
        return None


def read(out, directory, name):
    """The text of the file a Kustomization names, or None when it was not copied."""
    if not isinstance(name, str):
        return None
    path = pathlib.Path(os.path.normpath(directory / name))
    if not (path.is_relative_to(out) and path.is_file()):
        return None
    return path.read_text(encoding="utf-8", errors="replace")


def everything(kind, name):
    return True


def operations(body):
    return isinstance(body, list) and all(isinstance(op, dict) and "op" in op and "path" in op for op in body)


def manifest(body):
    """Whether body is one object, and not a list of them, which Kustomize unwraps."""
    stated = mapping(body).get("kind")
    return isinstance(stated, str) and not stated.lower().endswith("list")


def patch(bodies, target, renamed):
    """A test of whether a patch can change the object of a kind and a name. target is None for a
    patch without one, which changes what its bodies name."""
    if not bodies:
        return everything
    if target is None:
        if not all(manifest(b) and isinstance(mapping(b.get("metadata")).get("name"), str) for b in bodies):
            return everything

        def named_by_body(kind, name):
            return any(b["kind"].lower() == kind.lower() and (renamed or b["metadata"]["name"] == name) for b in bodies)
        return named_by_body
    wanted = lowered(target)
    if wanted is None or set(wanted) - TARGET_KEYS or not all(manifest(b) or operations(b) for b in bodies):
        return everything

    def named_by_target(kind, name):
        return not (wanted.get("kind") and not matches(wanted["kind"], kind)
                    or wanted.get("name") and not renamed and not matches(wanted["name"], name))
    return named_by_target


def patch_of(out, directory, field, entry, renamed):
    """The test of one entry of patches, patchesStrategicMerge or patchesJson6902."""
    if field == "patchesstrategicmerge":
        if not isinstance(entry, str):
            return patch([entry], None, renamed)
        text = None if "\n" in entry else read(out, directory, entry)  # a file's name, or the patch
        return patch(parsed(entry if text is None else text), None, renamed)
    low = lowered(entry)
    if low is None or set(low) - {"path", "patch", "target", "options"}:
        return everything
    texts = [low["patch"]] if low.get("patch") else []
    if low.get("path"):
        texts.append(read(out, directory, low["path"]))
    bodies = []
    for text in texts:
        found = parsed(text) if isinstance(text, str) else None
        if not found:
            return everything
        bodies += found
    return patch(bodies, low.get("target"), renamed)


def plain_labels(value):
    return isinstance(value, list) and all(
        (low := lowered(entry)) is not None and not set(low) - {"pairs", "includeselectors", "includetemplates"}
        for entry in value)


def found_component(out, root, component):
    """Whether component, a path relative to root, is a directory whose Kustomization was copied."""
    if not isinstance(component, str):
        return False
    path = pathlib.Path(os.path.normpath(root / component))
    return path.is_relative_to(out) and any((path / name).is_file() for name in KUSTOMIZATIONS)


def layers(found):
    """(file, is it Flux's, its keys) for each Kustomization or Component of found."""
    for path, doc in found:
        api, kind = str(mapping(doc).get("apiVersion", "")), mapping(doc).get("kind")
        if api.startswith("kustomize.toolkit.fluxcd.io/"):
            for key, spec in doc.items():
                if str(key).lower() == "spec":
                    yield path, True, mapping(spec)
        elif path.name in KUSTOMIZATIONS or (
                kind in ("Kustomization", "Component") and (not api or api.startswith("kustomize.config.k8s.io/"))):
            yield path, False, mapping(doc)


def patchers(out, found):
    """found is (path, document) for every object or Kustomization file under out. Returns, for
    each thing among them that may change an object, a test of whether it can change the object of
    a kind and a name."""
    every_layer = list(layers(found))
    renamed = any(str(key).lower() in ("nameprefix", "namesuffix") and value
                  for _, _, layer in every_layer for key, value in layer.items())
    tests = [everything for path, _ in found if path.name.endswith(".symlink")
             and path.name.removesuffix(".symlink") in KUSTOMIZATIONS]
    for path, flux, layer in every_layer:
        harmless = FLUX_HARMLESS if flux else KUSTOMIZE_HARMLESS
        for key, value in layer.items():
            field = str(key).lower()
            if field in harmless:
                continue
            if field in PATCH_FIELDS and isinstance(value, list):
                try:
                    tests += [patch_of(out, path.parent, field, entry, renamed) for entry in value]
                except rendered_proof.DuplicateKey:
                    raise Failed(f"{path.relative_to(out)}: a patch it holds or names has a key twice") from None
            elif not flux and field == "labels" and plain_labels(value):
                continue
            elif flux and field == "components" and isinstance(value, list):
                root = out / str(layer.get("path") or ".")  # relative to the repository's root
                if not all(found_component(out, root, component) for component in value):
                    tests.append(everything)
            elif value not in (None, [], {}):
                tests.append(everything)
    return tests


def understood(doc, repositories, patched, apis):
    """What helm needs to render the release doc, or None when it is not fully understood."""
    meta, spec = mapping(doc.get("metadata")), mapping(doc.get("spec"))
    chart = mapping(mapping(spec.get("chart")).get("spec"))
    source = mapping(chart.get("sourceRef"))
    name, namespace = meta.get("name"), meta.get("namespace")
    values = spec.get("values") or {}
    if (doc.get("apiVersion") != "helm.toolkit.fluxcd.io/v2"
            or "sops" in doc or {"chartRef", "valuesFrom", "postRenderers"} & set(spec) or {"valuesFile", "valuesFiles"} & set(chart)
            or "${" in rendered_proof.text(spec)
            or not named(name) or not (namespace is None or named(namespace)) or not isinstance(values, dict)
            or not (argument(chart.get("chart")) and argument(chart.get("version")))
            or source.get("kind") != "HelmRepository" or patched("HelmRelease", name)):
        return None
    wanted = source.get("namespace") or namespace
    matching = [r for r in repositories if mapping(r.get("metadata")).get("name") == source.get("name")
                and (not wanted or not mapping(r.get("metadata")).get("namespace")
                     or r["metadata"]["namespace"] == wanted)]
    url = mapping(matching[0].get("spec")).get("url") if len(matching) == 1 else None
    if (not isinstance(url, str) or not url.startswith(("http://", "https://")) or "${" in url
            or "sops" in matching[0] or patched("HelmRepository", source.get("name"))):
        return None
    target = spec.get("targetNamespace")
    release = spec.get("releaseName") or (f"{target}-{name}" if target else name)
    if not (named(release) and (target is None or named(target))):
        return None
    return [release, target or namespace or "default", chart["chart"], chart["version"], url,
            yaml.safe_dump(values, sort_keys=True), apis]


def template(inputs, cache):
    """The cached output of helm for these inputs."""
    release, namespace, chart, version, url, values, apis = inputs
    once = cache / (hashlib.sha256(json.dumps(inputs).encode()).hexdigest() + ".yaml")
    if not once.is_file():
        values_file = cache / "values.yaml"
        values_file.write_text(values, encoding="utf-8")
        flags = [word for api in apis for word in ("--api-versions", api)]
        run = subprocess.run(["helm", "template", release, chart, "--repo", url, "--version", version,
                              "--namespace", namespace, "--include-crds", "--is-upgrade", "--values", str(values_file), *flags],
                             capture_output=True, check=False)
        if run.returncode:  # helm's own message may quote the values
            raise Failed(f"helm template exited {run.returncode}; run it locally to read why")
        once.write_bytes(run.stdout)
    return once


def documents(out):
    """(path, position, document) for every object and Kustomization file under out. A .json file
    that cannot be read is left to the comparison, which sees its bytes."""
    for path in sorted(rendered_proof.files(out)):
        if path.name.endswith(".symlink") and path.name.removesuffix(".symlink") in KUSTOMIZATIONS:
            yield path, "1", {}
        if path.suffix not in (".yaml", ".yml", ".json") and path.name not in KUSTOMIZATIONS:
            continue
        try:
            found = list(rendered_proof.documents(path))
        except Exception as err:  # never the text: it may be a Secret's
            if path.suffix == ".json" and not isinstance(err, rendered_proof.DuplicateKey):
                continue
            raise Failed(f"{path.relative_to(out)}: {type(err).__name__}") from None
        for position, doc in found:
            if rendered_proof.is_object(doc) or path.name in KUSTOMIZATIONS:
                yield path, position, doc


def inputs_of(found, out, apis):
    """(path, position, key, inputs) for every release document; inputs is None for one that is
    left out."""
    patches = patchers(out, [(path, doc) for path, _, doc in found])

    def patched(kind, name):
        return any(reaches(kind, str(name)) for reaches in patches)

    repositories = [doc for _, _, doc in found if mapping(doc).get("kind") == "HelmRepository"]
    releases = []
    for path, position, doc in found:
        if mapping(doc).get("kind") == "HelmRelease":
            meta = mapping(doc.get("metadata"))
            releases.append([path, position, meta.get("namespace"), meta.get("name"),
                             understood(doc, repositories, patched, apis)])
    # A namesake that is left out may be this release under another spelling, when either names no
    # namespace: it then changes what is deployed. One left out this way can leave another out.
    while True:
        out_ = [(namespace, name) for _, _, namespace, name, inputs in releases if inputs is None]
        more = [r for r in releases if r[4] is not None
                and any(r[3] == name and not (r[2] and namespace) for namespace, name in out_)]
        if not more:
            break
        for release in more:
            release[4] = None
    return [(path, position, f"{namespace or '-'}/{name}", inputs)
            for path, position, namespace, name, inputs in releases]


def render(tree, out, cache, directories, apis=()):
    out.mkdir(parents=True)
    cache.mkdir(parents=True, exist_ok=True)
    copied = {}
    for directory in directories:
        copy(tree, out, directory, copied)
    seen = {}
    for path, position, key, inputs in inputs_of(list(documents(out)), out, list(apis)):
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
        render(pathlib.Path(argv[0]), pathlib.Path(argv[1]), pathlib.Path(argv[2]), argv[3:],
               os.environ.get("API_VERSIONS", "").split())
    except Failed as err:
        print(f"nothing is proven: {err}", file=sys.stderr)
        return 1
    except Exception as err:  # a traceback could quote a value
        print(f"nothing is proven: {type(err).__name__}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
