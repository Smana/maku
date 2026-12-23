#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Render one side of a proof. Usage: render.py TREE OUT CACHE DIR...

Copy it to .github/scripts/ beside rendered_proof.py. Every file under each DIR of TREE, but for
.git, is copied to OUT as written, and a symbolic link as its target text in <path>.symlink: none is
followed. Each HelmRelease that is not left out is rendered into <its file>.helm-<its position in
it>.yaml, and OUT/rendered.txt lists each <namespace>/<name> whose every release was rendered, with -
for no namespace. CACHE is shared by both sides: the same inputs are rendered once.

Every release is left out when something under the DIRs may change what one deploys. The files read
for that are *.yaml, *.yml, *.json and those named Kustomization. One named kustomization.yaml,
kustomization.yml or Kustomization is read as Kustomize's, whatever its apiVersion. Any other
document is read as Kustomize's or as Flux's when its apiVersion, a key in any case, is of the group
kustomize.config.k8s.io or kustomize.toolkit.fluxcd.io. Harmless are only these keys, spelled exactly
so: those of KUSTOMIZE_HARMLESS; those of OBJECT_KEYS in Flux's, and of FLUX_HARMLESS in its spec; and
  - components, when each is a directory with a Kustomization under the DIRs;
  - labels of Kustomize's, when they hold only pairs and include flags;
  - patches, patchesStrategicMerge and patchesJson6902, when each entry holds only path, patch and
    target, and the target only Kustomize's own keys and a kind of plain letters that is not
    HelmRelease, HelmRepository or Kustomization in any case. What a patch says is never read.
The namespace that Kustomize or Flux sets is not applied: helm gets the file's, or default.
Any other key may change every release, and so may a linked Kustomization, a .json file that is not
YAML, and a document with items, but for a v1 List, whose items are read one by one.

One release is left out unless all of this holds:
  - it is a helm.toolkit.fluxcd.io/v2 HelmRelease whose spec.chart.spec names a chart, a version and
    a HelmRepository;
  - it has no chartRef, valuesFrom, postRenderers, upgrade.preserveValues, chart.spec.valuesFile or
    chart.spec.valuesFiles;
  - a HelmRepository of that name is under the DIRs in the namespace the release looks in, or one of
    the two names no namespace; and all of that name, in any namespace, have one http(s) URL;
  - neither it nor one of these is encrypted with SOPS, or holds "${", a Flux substitution, in its
    spec or its URL;
  - its names are plain names, and its values a mapping;
  - its chart, subcharts included, does not read the cluster, which this render cannot show. No template
    action, in any file of the chart or in the values, holds `lookup`, `.Release.Revision`, helm's own
    version, a test of the Kubernetes version other than a comparison (its text, or a cloud provider's
    suffix such as -eks), or .Release or .Capabilities as a whole in a function that reads any field; and
    each API it asks for is named, in quotes, and is one of API_VERSIONS, SERVED or ABSENT;
  - no release of its name is left out while one of that name gives no namespace.

Why a release was left out is on stderr: the file and the key or the field, never a value of a manifest.

API_VERSIONS, in the environment, lists the APIs the cluster has, each spelled as the charts ask for it:
<group>/<version>, or <group>/<version>/<Kind>. KUBE_VERSION is the cluster's Kubernetes version, with its
suffix; without it helm takes its own default, and stdout says so.
helm renders an upgrade, as Flux does for a release that already runs.
Exit 1: a DIR is not a path inside TREE; a .yaml, .yml or Kustomization file cannot be read as YAML;
one of those or a .json file has a key twice in one mapping; two files would land on one; OUT is
there already; or helm failed. The message names files, and no value they hold.
"""
import hashlib
import io
import json
import os
import pathlib
import re
import shutil
import subprocess
import sys
import tarfile

import yaml

import rendered_proof

NAME = re.compile(r"[a-z0-9]([a-z0-9.-]*[a-z0-9])?")
KUSTOMIZATIONS = ("kustomization.yaml", "kustomization.yml", "Kustomization")
KUSTOMIZE_GROUP, FLUX_GROUP = "kustomize.config.k8s.io", "kustomize.toolkit.fluxcd.io"
# The keys that leave the spec of a HelmRelease and of a HelmRepository as written. Not images, which
# rewrites every containers[] and initContainers[] of a spec, values included.
KUSTOMIZE_HARMLESS = {
    "apiVersion", "kind", "metadata", "resources", "bases", "namespace", "configMapGenerator", "secretGenerator",
    "generatorOptions", "commonLabels", "commonAnnotations", "sortOptions", "buildMetadata"}
FLUX_HARMLESS = {
    "interval", "retryInterval", "timeout", "path", "sourceRef", "prune", "deletionPolicy", "wait", "healthChecks",
    "healthCheckExprs", "dependsOn", "serviceAccountName", "kubeConfig", "suspend", "force", "targetNamespace",
    "commonMetadata", "decryption", "ignoreMissingComponents"}
OBJECT_KEYS = {"apiVersion", "kind", "metadata", "spec", "status"}
PATCH_KEYS = {"path", "patch", "target"}  # not options; without them too, a patch may change the kind
TARGET_KEYS = {"group", "version", "kind", "name", "namespace", "labelSelector", "annotationSelector"}
LABEL_KEYS = {"pairs", "includeSelectors", "includeTemplates"}
DEPLOYING = {"helmrelease", "helmrepository", "kustomization"}  # a patched Flux Kustomization may patch

# What a chart may ask for without API_VERSIONS, because helm and the cluster give the same answer.
# helm says yes to every built-in <group>/<version> it knows, removed ones such as policy/v1beta1
# included, and no to every <group>/<version>/<Kind>. So SERVED holds what every supported cluster has...
SERVED = {
    "v1", "admissionregistration.k8s.io/v1", "apiextensions.k8s.io/v1", "apps/v1", "autoscaling/v1", "autoscaling/v2",
    "batch/v1", "networking.k8s.io/v1", "policy/v1", "rbac.authorization.k8s.io/v1", "storage.k8s.io/v1"}
# ...and ABSENT what none has. On OpenShift, empty it.
ABSENT = {
    "security.openshift.io/v1", "route.openshift.io/v1", "route.openshift.io/v1/Route", "policy/v1beta1/PodSecurityPolicy",
    "extensions/v1beta1/Ingress", "networking.k8s.io/v1beta1/Ingress"}
# A template action, with quoted text that may hold "}}", or a comment.
ACTION = re.compile(r"""\{\{(?:-\s)?\s*(?P<comment>/\*.*?\*/)\s*-?\}\}
    |\{\{(?:"(?:\\.|[^"\\])*"|`[^`]*`|'(?:\\.|[^'\\])*'|[^}"`']|\}(?!\}))*\}\}""", re.S | re.X)
HAS_API = re.compile(r"""\bAPIVersions\.Has\s+(?:"([^"\\]*)"|`([^`]*)`)|\bhas\s+"([^"\\]*)"\s+[$\w.]*\.APIVersions\b(?!\.)""")
ANY_FIELD = r"\b(?:to\w*(?:Json|Yaml|Toml|String)|print\w*|range|index|get|dig|pluck|pick|omit|values)"
WHOLE = (r"""ANY\s+(?:"[^"]*"\s+|\$\w+(?:\s*,\s*\$\w+)?\s*:?=\s*)*\(?[$\w.]*\.(?:Release|Capabilities)\b(?!\.)"""
         r"""|\.(?:Release|Capabilities)\s*\)?\s*\|\s*ANY""")
VALUES = "values"  # where cluster_reads finds a release's own values: it names nothing they hold
READS = {
    "lookup": re.compile(r"\blookup\b"),
    ".Release.Revision": re.compile(r"\bRevision\b"),
    "the text of the Kubernetes version": re.compile(  # a provider's name in it, then any test but a comparison
        r"""(?:[-+]\(?|\b(?:contains|regex\w+|has(?:Pre|Suf)fix)\s+["`][^"`]*)(?:eks|gke|aks|k3s|rke)"""
        r"|\A(?!.*\bsemverCompare\b).*\bGitVersion\b|\A(?=.*\bKubeVersion\b).*"
        r"(?:\b(?:contains|regex\w+|has(?:Pre|Suf)fix|split\w*|trim\w*)\b|\.(?:Prerelease|Metadata)\b)", re.S),
    "the version of helm": re.compile(r"\bHelmVersion\b"),
    ".Release or .Capabilities as a whole": re.compile(WHOLE.replace("ANY", ANY_FIELD)),
}


class Failed(Exception):
    pass


class LeftOut(Exception):
    """A release that is not rendered, with the field that says why, and never its value."""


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


def harmless_patch(entry):
    """Whether a patch names the kind it changes, and that kind deploys no release. Its body is not read."""
    target = mapping(mapping(entry).get("target"))
    kind = target.get("kind")
    return (isinstance(kind, str) and re.fullmatch("[A-Za-z]+", kind) is not None and kind.lower() not in DEPLOYING
            and not set(entry) - PATCH_KEYS and not set(target) - TARGET_KEYS)


def plain_label(entry):
    return isinstance(entry, dict) and not set(entry) - LABEL_KEYS


def found_component(out, root, component):
    """Whether component, a path relative to root, is a directory whose Kustomization was copied."""
    if not isinstance(component, str):
        return False
    path = pathlib.Path(os.path.normpath(root / component))
    return path.is_relative_to(out) and any((path / name).is_file() for name in KUSTOMIZATIONS)


def changes_releases(out, path, doc):
    """The key by which doc may be a Kustomization that changes what a release deploys, or None. A doc of None
    cannot be read, and items a list that Kustomize unwraps and rendered_proof.py does not."""
    if doc is None:
        return "it cannot be read"
    if "items" in mapping(doc):
        return "items"
    groups = {str(value).split("/")[0] for key, value in mapping(doc).items() if str(key).lower() == "apiversion"}
    checks = dict.fromkeys(("patches", "patchesStrategicMerge", "patchesJson6902"), harmless_patch)
    if path.name in KUSTOMIZATIONS or KUSTOMIZE_GROUP in groups:
        layer, harmless, root, prefix = mapping(doc), KUSTOMIZE_HARMLESS, path.parent, ""
        checks["labels"] = plain_label
    elif FLUX_GROUP in groups:
        for key in doc:
            if key not in OBJECT_KEYS:
                return str(key)
        layer, harmless, prefix = mapping(doc.get("spec")), FLUX_HARMLESS, "spec."
        root = out / str(layer.get("path") or ".")  # relative to the repository's root
    else:
        return None
    checks["components"] = lambda component: found_component(out, root, component)
    for key, value in layer.items():
        entries = value or []
        if key in harmless:
            continue
        if key not in checks or not isinstance(entries, list):
            return f"{prefix}{key}"
        for index, entry in enumerate(entries):
            if not checks[key](entry):
                return f"{prefix}{key}[{index}]"
    return None


def understood(doc, repositories, apis, kube):
    """What helm needs to render the release doc; LeftOut when it is not fully understood."""
    meta, spec = mapping(doc.get("metadata")), mapping(doc.get("spec"))
    chart = mapping(mapping(spec.get("chart")).get("spec"))
    source = mapping(chart.get("sourceRef"))
    name, namespace, target = meta.get("name"), meta.get("namespace"), spec.get("targetNamespace")
    values = spec.get("values") or {}
    release = spec.get("releaseName") or (f"{target}-{name}" if target else name)
    fields = [("spec." + key, key not in spec) for key in ("chartRef", "valuesFrom", "postRenderers")]
    fields += [("spec.chart.spec." + key, key not in chart) for key in ("valuesFile", "valuesFiles")]
    fields += [
        ("apiVersion", doc.get("apiVersion") == "helm.toolkit.fluxcd.io/v2"),
        ("sops", "sops" not in doc),
        ("metadata.name", named(name)),
        ("metadata.namespace", namespace is None or named(namespace)),
        ("spec.values", isinstance(values, dict)),
        ("spec.upgrade.preserveValues", not mapping(spec.get("upgrade")).get("preserveValues")),
        ("spec.chart.spec.chart", argument(chart.get("chart"))),
        ("spec.chart.spec.version", argument(chart.get("version"))),
        ("spec.chart.spec.sourceRef.kind", source.get("kind") == "HelmRepository"),
        ("spec.targetNamespace", target is None or named(target)),
        ("spec.releaseName", named(release))]
    fields += [(f'spec.{key} holds "${{"', "${" not in rendered_proof.text({key: value})) for key, value in spec.items()]
    for field, plain in fields:
        if not plain:
            raise LeftOut(field)
    # Kustomize or Flux may set the namespace, so the URL must be the same in every one.
    same_name = [r for r in repositories if mapping(r.get("metadata")).get("name") == source.get("name")]
    urls = [None if "sops" in r else mapping(r.get("spec")).get("url") for r in same_name]
    wanted = source.get("namespace") or namespace
    if not any(not wanted or mapping(r.get("metadata")).get("namespace") in (None, wanted) for r in same_name):
        raise LeftOut("spec.chart.spec.sourceRef: no such HelmRepository under the DIRs")
    url = urls[0]
    if (not isinstance(url, str) or not url.startswith(("http://", "https://")) or "${" in url
            or any(other != url for other in urls)):
        raise LeftOut("spec.chart.spec.sourceRef: the HelmRepositories of that name do not have one plain http(s) URL")
    return [release, target or namespace or "default", chart["chart"], chart["version"], url,
            yaml.safe_dump(values, sort_keys=True), apis, kube]


def pull(inputs, cache):
    """The archive of the chart, pulled once: what is scanned is what is rendered."""
    chart, version, url = inputs[2:5]
    directory = cache / hashlib.sha256(json.dumps([chart, version, url]).encode()).hexdigest()
    if not directory.is_dir():
        directory.mkdir()
        run = subprocess.run(["helm", "pull", chart, "--repo", url, "--version", version, "--destination", str(directory)],
                             capture_output=True, check=False)
        if run.returncode:
            raise Failed(f"helm pull exited {run.returncode}; run it locally to read why")
    archive, = directory.iterdir()
    return archive


def texts(data):
    """(path, text) for every file of a chart's archive, and of the archives in it."""
    with tarfile.open(fileobj=io.BytesIO(data)) as archive:
        for entry in archive:
            if entry.isfile():
                body = archive.extractfile(entry).read()
                if entry.name.endswith(".tgz"):
                    yield from texts(body)
                else:
                    yield entry.name, body.decode("utf-8", "replace")


def cluster_reads(files, apis):
    """What the template actions of these (path, text) take from the cluster and the render cannot know."""
    reads = set()
    for path, body in files:
        body = ACTION.sub(lambda match: "" if match["comment"] else match[0], body)
        if "/templates/" in path and "{{" in ACTION.sub("", body):
            reads.add("a template that cannot be read")
        # Both readings of where an action ends: outside templates, a quote may be an apostrophe.
        for action in {match[0] for match in ACTION.finditer(body)} | set(re.findall(r"\{\{.*?\}\}", body, re.S)):
            reads.update(what for what, pattern in READS.items() if pattern.search(action))
            for api in map("".join, HAS_API.findall(action)):
                if api not in SERVED | ABSENT | set(apis):
                    reads.add("an API that is not written out" if path == VALUES else f"the API {api}")
            if re.search(r"\bAPIVersions\b", HAS_API.sub("", action)):
                reads.add("an API that is not written out")
    return sorted(reads)


def template(inputs, cache):
    """The cached output of helm for these inputs."""
    release, namespace, _, _, _, values, apis, kube = inputs
    once = cache / (hashlib.sha256(json.dumps(inputs).encode()).hexdigest() + ".yaml")
    if not once.is_file():
        values_file = cache / "values.yaml"
        values_file.write_text(values, encoding="utf-8")
        flags = [word for api in apis for word in ("--api-versions", api)]
        flags += ["--kube-version", kube] if kube else []
        run = subprocess.run(["helm", "template", release, str(pull(inputs, cache)), "--namespace", namespace,
                              "--include-crds", "--is-upgrade", "--values", str(values_file), *flags],
                             capture_output=True, check=False)
        if run.returncode:  # helm's own message may quote the values
            raise Failed(f"helm template exited {run.returncode}; run it locally to read why")
        once.write_bytes(run.stdout)
    return once


def documents(out):
    """(path, position, document) for every document of the files that may hold an object or a
    Kustomization. The document is None when it cannot be read: a linked Kustomization, or a .json file
    that is not YAML, which the comparison sees as bytes."""
    links = {f"{name}.symlink" for name in KUSTOMIZATIONS}
    for path in sorted(rendered_proof.files(out)):
        if path.name in links:
            yield path, "1", None
        if path.suffix not in (".yaml", ".yml", ".json") and path.name not in KUSTOMIZATIONS:
            continue
        try:
            found = list(rendered_proof.documents(path))
        except Exception as err:  # never the text: it may be a Secret's
            if path.suffix != ".json" or isinstance(err, rendered_proof.DuplicateKey):
                raise Failed(f"{path.relative_to(out)}: {type(err).__name__}") from None
            found = [("1", None)]
        for position, doc in found:
            yield path, position, doc


def say(line):
    print(rendered_proof.shown(line), file=sys.stderr)


def doubtful(releases):
    """The names of which one release is left out and one names no namespace: they may be the same."""
    return ({str(name) for _, _, _, name, inputs in releases if inputs is None}
            & {str(name) for _, _, namespace, name, _ in releases if not namespace})


def inputs_of(found, out, cache, apis, kube):
    """(path, position, key, inputs) for every release document; inputs is None for one that is
    left out, and stderr says why."""
    release_documents = [(path, position, doc) for path, position, doc in found if mapping(doc).get("kind") == "HelmRelease"]
    stops = [(path, key) for path, _, doc in found if (key := changes_releases(out, path, doc)) is not None]
    if release_documents:
        for path, key in stops:
            say(f"no release is rendered: {path.relative_to(out)}: {key}")
    repositories = [doc for _, _, doc in found if mapping(doc).get("kind") == "HelmRepository"]
    releases = []
    for path, position, doc in release_documents:
        meta = mapping(doc.get("metadata"))
        try:
            inputs = understood(doc, repositories, apis, kube)
        except LeftOut as why:
            say(f"not rendered: {path.relative_to(out)} (document {position}): {why}")
            inputs = None
        releases.append((path, position, meta.get("namespace"), meta.get("name"), inputs))
    doubts = doubtful(releases)
    for index, (path, position, namespace, name, inputs) in enumerate(releases):
        if stops or inputs is None or str(name) in doubts:
            continue
        try:
            reads = cluster_reads([*texts(pull(inputs, cache).read_bytes()), (VALUES, inputs[5])], apis)
        except (Failed, OSError, tarfile.TarError) as err:
            raise Failed(f"{path.relative_to(out)} (document {position}): {err}") from None
        if reads:
            say(f"not rendered: {path.relative_to(out)} (document {position}): "
                f"spec.chart: what it deploys depends on the cluster: {', '.join(reads)}")
            releases[index] = (path, position, namespace, name, None)
    doubts = doubtful(releases)
    result = []
    for path, position, namespace, name, inputs in releases:
        if inputs is not None and str(name) in doubts:
            say(f"not rendered: {path.relative_to(out)} (document {position}): another release of its metadata.name is not")
            inputs = None
        result.append((path, position, f"{namespace or '-'}/{name}", None if stops else inputs))
    return result


def render(tree, out, cache, directories, apis=(), kube=""):
    out.mkdir(parents=True)
    cache.mkdir(parents=True, exist_ok=True)
    copied = {}
    for directory in directories:
        copy(tree, out, directory, copied)
    seen = {}
    for path, position, key, inputs in inputs_of(list(documents(out)), out, cache, list(apis), kube):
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
    kube = os.environ.get("KUBE_VERSION", "")
    print(rendered_proof.shown(f"Kubernetes {kube}, from KUBE_VERSION" if kube else
                               "KUBE_VERSION is not set: helm renders for its own default Kubernetes version"))
    try:
        render(pathlib.Path(argv[0]), pathlib.Path(argv[1]), pathlib.Path(argv[2]), argv[3:],
               os.environ.get("API_VERSIONS", "").split(), kube)
    except Failed as err:
        print(rendered_proof.shown(f"nothing is proven: {err}"), file=sys.stderr)
        return 1
    except Exception as err:  # a traceback could quote a value
        print(f"nothing is proven: {type(err).__name__}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
