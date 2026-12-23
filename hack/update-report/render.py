#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Render a public repository's last merged Renovate updates, before and after each one.

Usage: render.py OWNER/NAME --work DIR [--updates 50] [--author app/renovate]

Throwaway: it exists to show five maintainers what their own updates deployed. It reads the
repository and its merged pull requests, renders the HelmReleases each update touched, and writes
DIR/updates.json with one proof.json per update. Whatever keeps the render from being what the
cluster gets is written in the update's "doubts", and such an update is never counted as versions only. `go run ./hack/update-report DIR` turns that into
the page. It writes nothing to GitHub, uses no registry login, and never prints a rendered value.
Needs git, gh (signed in), helm and PyYAML. A second run reuses DIR's clone and charts.
"""
import argparse
import hashlib
import importlib.util
import json
import os
import pathlib
import re
import shutil
import subprocess
import sys
import tarfile

import yaml

# Appended: that directory holds a render.py of its own.
PROOFS = pathlib.Path(__file__).resolve().parents[2] / "examples/proofs/rendered"
sys.path.append(str(PROOFS))
import rendered_proof  # noqa: E402  (the proof's own comparison)

# Its renderer has this file's name, so it is imported by path, for what it says a chart reads.
_spec = importlib.util.spec_from_file_location("proof_render", PROOFS / "render.py")
proof_render = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(proof_render)
# What cluster_reads finds, as a page says it: what the chart depends on.
READS = {
    "lookup": "objects already in the cluster",
    ".Release.Revision": "the release's revision number",
    "the text of the Kubernetes version": "the text of the Kubernetes version",
    "the version of helm": "the version of Helm",
    ".Release or .Capabilities as a whole": "everything about the release or the cluster",
    "a template that cannot be read": "a template this script cannot read",
}

FLUX = re.compile(r"^ *(- *)?kind: *[\"']?(HelmRelease|HelmRepository|OCIRepository|Kustomization)\b", re.M)
KUSTOMIZATIONS = ("kustomization.yaml", "kustomization.yml", "Kustomization")
NAME = re.compile(r"[a-z0-9]([a-z0-9.-]*[a-z0-9])?")  # what helm cannot take for a flag
EXACT = re.compile(r"v?\d+\.\d+\.\d+[-+.0-9A-Za-z]*")
QUERY = """query($q: String!, $after: String) { search(query: $q, type: ISSUE, first: 50, after: $after) {
  pageInfo { hasNextPage endCursor }
  nodes { ... on PullRequest { number title changedFiles author { __typename login } mergedBy { __typename login }
    autoMergeRequest { enabledBy { __typename } }
    reviews(first: 100) { pageInfo { hasNextPage } nodes { state author { __typename } } }
    commits(first: 100) { pageInfo { hasNextPage } nodes { commit {
      authors(first: 10) { pageInfo { hasNextPage } nodes { user { login } } } committer { email user { login } } } } }
    timelineItems(first: 100, itemTypes: [AUTO_MERGE_ENABLED_EVENT, AUTO_SQUASH_ENABLED_EVENT, AUTO_REBASE_ENABLED_EVENT]) {
      pageInfo { hasNextPage } nodes { ... on AutoMergeEnabledEvent { actor { __typename } }
      ... on AutoSquashEnabledEvent { actor { __typename } } ... on AutoRebaseEnabledEvent { actor { __typename } } } }
    files(first: 100) { pageInfo { hasNextPage } nodes { path } }
    mergeCommit { oid parents(first: 1) { nodes { oid
      associatedPullRequests(first: 20) { pageInfo { hasNextPage } nodes { number } } } } } } } } }"""


class NotRendered(Exception):
    """Why an update could not be rendered, in words a page may print."""


def run(*args, cwd=None, env=None, stdin=None):
    return subprocess.run(args, cwd=cwd, env=env, input=stdin, capture_output=True, text=True, timeout=300, check=True).stdout


def merged(repository, author):
    """The merged updates, newest first, read a page at a time."""
    after = None
    while True:
        args = ["gh", "api", "graphql", "-f", "query=" + QUERY, "-f",
                f"q=repo:{repository} is:pr is:merged author:{author} sort:created-desc"]
        page = json.loads(run(*args, *(["-f", "after=" + after] if after else [])))["data"]["search"]
        yield from page["nodes"]
        if not page["pageInfo"]["hasNextPage"]:
            return
        after = page["pageInfo"]["endCursor"]


def bot(actor):
    """Whether GitHub says actor is a bot. Somebody it no longer knows is taken for a person."""
    return bool(actor) and actor.get("__typename") == "Bot"


def alone(node):
    """Whether the pull request's record shows that its author, a bot, merged it and that no person
    had a part. A list longer than the page read shows nothing."""
    author, merger = node["author"], node["mergedBy"]
    if not bot(author) or not bot(merger) or merger["login"] != author["login"]:
        return False
    lists = [node[k] for k in ("reviews", "commits", "timelineItems")]
    lists += [c["commit"]["authors"] for c in node["commits"]["nodes"]]
    if any(found["pageInfo"]["hasNextPage"] for found in lists):
        return False
    # A dismissed review may have been an approval.
    if any(r["state"] in ("APPROVED", "DISMISSED") and not bot(r["author"]) for r in node["reviews"]["nodes"]):
        return False
    enabled = [e["actor"] for e in node["timelineItems"]["nodes"]]
    if request := node["autoMergeRequest"]:
        enabled.append(request["enabledBy"])
    if not all(map(bot, enabled)):
        return False
    names = (author["login"], author["login"] + "[bot]")
    own = lambda who: mapping(who.get("user")).get("login") in names
    for found in node["commits"]["nodes"]:
        commit = found["commit"]
        authors, committer = commit["authors"]["nodes"], mapping(commit["committer"])
        # GitHub itself commits what is written through its API.
        if not authors or not all(map(own, authors)) or not (own(committer) or committer.get("email") == "noreply@github.com"):
            return False
    return True


def documents(path):
    """The Kubernetes objects of a file."""
    if path.is_symlink() or not path.is_file():
        return []
    try:
        docs = [d for _, d in rendered_proof.documents(path)]
    except Exception as err:  # PyYAML's constructors raise ValueError and KeyError too
        raise NotRendered("a file it needs is not plain YAML") from err
    return [d for d in docs if isinstance(d, dict) and d.get("kind") and d.get("apiVersion")]


def scan(tree):
    """(path, object) for every file of a tree that may deploy a chart or patch one, and the text
    of those that cannot be read."""
    objects, unreadable = [], []
    for path in sorted(tree.rglob("*")):
        name = path.relative_to(tree).as_posix()
        if ((path.suffix not in (".yaml", ".yml") and path.name not in KUSTOMIZATIONS)
                or ".git" in path.parts or path.is_symlink() or not path.is_file()):
            continue
        content = path.read_text(encoding="utf-8", errors="replace")
        if path.name not in KUSTOMIZATIONS and not FLUX.search(content):
            continue
        try:
            docs = [d for _, d in rendered_proof.documents(path)]
        except Exception:  # kept as text: it may name a release or a source
            unreadable.append(content)
            continue
        objects += [(name, d) for d in docs if isinstance(d, dict)]
    return objects, unreadable


def flux_objects(objects):
    """The HelmReleases and chart sources among objects, by kind."""
    out = {"HelmRelease": [], "HelmRepository": [], "OCIRepository": []}
    for _, doc in objects:
        if doc.get("kind") in out and doc.get("apiVersion"):
            out[doc["kind"]].append(doc)
    return out


def mapping(value):
    return value if isinstance(value, dict) else {}


def meta(doc):
    m = mapping(doc.get("metadata"))
    return m.get("namespace"), m.get("name")


def source(flux, kind, ref, namespace):
    """The spec of a release's chart source, when the repository leaves no doubt which it is."""
    found = [d for d in flux.get(kind, []) if meta(d)[1] == ref.get("name")]
    if not found:
        raise NotRendered("its chart's source is not in the repository")
    wanted = ref.get("namespace") or namespace
    exact = [d for d in found if meta(d)[0] == wanted]
    pool = exact if wanted and exact and all(meta(d)[0] for d in found) else found
    if any("sops" in d for d in pool):
        raise NotRendered("its chart's source is encrypted")
    if len({rendered_proof.text([mapping(d.get("spec")).get(k) for k in ("url", "ref")]) for d in pool}) > 1:
        raise NotRendered("the repository holds different sources of one name")
    return mapping(pool[0].get("spec"))


def chart_of(release, flux):
    """(url or oci reference, chart name or None, version) of a HelmRelease."""
    spec, namespace = mapping(release.get("spec")), meta(release)[0]
    if "sops" in release:
        raise NotRendered("its release is encrypted")
    if ref := spec.get("chartRef"):
        if ref.get("kind") != "OCIRepository":
            raise NotRendered("its chart comes from a Git source")
        oci = source(flux, "OCIRepository", ref, namespace)
        pin = mapping(oci.get("ref"))
        if pin.get("digest"):
            raise NotRendered("its chart is pinned by a digest")
        # As Flux reads it: semver wins over tag.
        url, name, version = oci.get("url"), None, str(pin.get("semver") or pin.get("tag") or "")
    else:
        chart = mapping(mapping(spec.get("chart")).get("spec"))
        ref = mapping(chart.get("sourceRef"))
        if not chart:
            raise NotRendered("the changed file is an overlay: it names no chart")
        if ref.get("kind") != "HelmRepository":
            raise NotRendered("its chart comes from a Git source")
        url = source(flux, "HelmRepository", ref, namespace).get("url")
        name, version = chart.get("chart"), str(chart.get("version") or "")
        if str(url).startswith("oci://"):
            url, name = f"{url.rstrip('/')}/{name}", None
    # Both reach helm's command line, so neither may read as a flag or a local path.
    if not str(url).startswith(("https://", "http://", "oci://")) or str(name).startswith("-"):
        raise NotRendered("its chart's source is not an address this script reads")
    return url, name, version


def values_of(release):
    return yaml.safe_dump(mapping(release.get("spec")).get("values") or {}, sort_keys=True)


class Helm:
    def __init__(self, work):
        self.charts, self.log, self.done = work / "charts", work / "helm.log", {}
        home = work / "helm"
        home.mkdir(parents=True, exist_ok=True)
        # Its own empty configuration: no login of this machine is ever used.
        self.env = {**{k: v for k, v in os.environ.items() if not k.startswith("HELM_")},
                    "HELM_CONFIG_HOME": str(home / "config"), "HELM_CACHE_HOME": str(home / "cache"),
                    "HELM_DATA_HOME": str(home / "data"), "DOCKER_CONFIG": str(home / "docker")}

    def call(self, *args, stdin=None):
        try:
            return run("helm", *args, env=self.env, stdin=stdin)
        except subprocess.TimeoutExpired as err:
            raise NotRendered("helm did not answer in five minutes") from err
        except subprocess.CalledProcessError as err:
            with self.log.open("a", encoding="utf-8") as log:  # local only: the text may hold a value
                log.write(err.stderr + "\n")
            text = err.stderr.lower()
            if any(w in text for w in ("401", "403", "unauthorized", "denied")):
                raise NotRendered("its registry needs a login") from err
            if any(w in text for w in ("not found", "404", "no such host", "no chart version")):
                raise NotRendered("its chart or that version no longer exists") from err
            raise NotRendered("helm template failed") from err

    def kube_version(self):
        """The Kubernetes version helm renders for when told none, "" when it does not say."""
        probe = self.charts.parent / "probe"
        try:  # whatever fails here costs the page a version, never the run its updates
            (probe / "templates").mkdir(parents=True, exist_ok=True)
            (probe / "Chart.yaml").write_text("apiVersion: v2\nname: probe\nversion: 0.1.0\n", encoding="utf-8")
            (probe / "templates/v.yaml").write_text("kubeVersion: {{ .Capabilities.KubeVersion.Version }}\n", encoding="utf-8")
            said = re.search(r"^kubeVersion: (v\d+\.\d+\.\d+)$", self.call("template", "probe", str(probe)), re.M)
        except (NotRendered, OSError):
            return ""
        return said[1] if said else ""

    def pull(self, url, name, version):
        if not EXACT.fullmatch(version):
            raise NotRendered("its chart's version is not exact")
        folder = self.charts / hashlib.sha256(f"{url} {name} {version}".encode()).hexdigest()[:16]
        if not list(folder.glob("*.tgz")):
            folder.mkdir(parents=True, exist_ok=True)
            self.call("pull", *([url] if name is None else [name, "--repo", url]), "--version", version, "--destination", str(folder))
        return str(next(folder.glob("*.tgz")))

    def reads(self, release, flux):
        """What the release's chart, subcharts included, takes from the cluster and no render knows."""
        data = pathlib.Path(self.pull(*chart_of(release, flux))).read_bytes()
        try:
            files = [*proof_render.texts(data), (proof_render.VALUES, values_of(release))]
        except tarfile.TarError:  # helm renders a chart that holds one, so a change seen still counts
            return ["a chart holds an archive this script cannot read, so what it reads is not known"]
        return [read_words(found) for found in proof_render.cluster_reads(files, ())]  # no API is declared

    def template(self, release, flux, again=False, crds=False):
        """One release rendered. The same inputs are rendered once, as the proof does, unless again."""
        spec = mapping(release.get("spec"))
        namespace, name = meta(release)
        target = spec.get("targetNamespace")
        full = spec.get("releaseName") or (f"{target}-{name}" if target else name)
        namespace = target or namespace or "default"
        if not all(isinstance(v, str) and NAME.fullmatch(v) for v in (full, namespace)):
            raise NotRendered("its release has no plain name")
        chart = self.pull(*chart_of(release, flux))
        flags = ["--include-crds"] if crds else []
        values = values_of(release)
        key = (full, namespace, chart, values, crds)
        if again or key not in self.done:
            self.done[key] = self.call("template", full, chart, "--namespace", namespace, *flags,
                                       "--is-upgrade", "--values", "-", stdin=values)
        return self.done[key]

    def generates(self, release, flux, folder):
        """Whether two renders of one release differ: its chart makes a certificate or a password."""
        for side in ("one", "two"):
            (folder / side).mkdir(parents=True)
            (folder / side / "helm.yaml").write_text(self.template(release, flux, again=side == "two"), encoding="utf-8")
        (one, first), (two, second) = (rendered_proof.load(folder / side) for side in ("one", "two"))
        return any(True for _ in rendered_proof.compare(one, two, (first, second)))


def objects_of(text, folder):
    """{identity: object} of a render."""
    path = folder / "render.yaml"
    path.write_text(text, encoding="utf-8")
    found = {rendered_proof.identity(d, "crds"): d for _, d in rendered_proof.documents(path) if rendered_proof.is_object(d)}
    path.unlink()
    return found


def strength(policy):
    """How much of a chart's crds/ an upgrade.crds policy applies."""
    return {"Skip": 0, "CreateReplace": 2}.get(policy, 1)


def applied(base, head):
    """What an upgrade applies of the charts' crds/ folders, as the two lists the comparison reads.
    base and head are {identity: (upgrade.crds, object)}. helm-controller's default is Create: new
    definitions are created and existing ones left. CreateReplace also replaces them. Nothing is
    ever deleted."""
    before, after = [], []
    for key, (policy, doc) in head.items():
        if policy == "Skip":
            continue
        if key not in base:
            after.append(doc)
        elif policy == "CreateReplace":
            before.append(base[key][1])
            after.append(doc)
    return before, after


def read_words(found):
    """One of cluster_reads' findings, as a doubt."""
    if found in READS:
        said = READS[found]
    else:
        # An API's name is the chart's own text: only a plain one reaches the page.
        api = found.removeprefix("the API ")
        # GitHub makes a link of "www." wherever it stands.
        plain = api != found and re.fullmatch(r"[A-Za-z0-9./-]{1,58}", api) and "www." not in api.lower()
        said = f"whether it has the API {api}" if plain else "whether it has an API it does not name"
    return "a chart's files can read the cluster: " + said


def touched(changed, flux):
    """The HelmReleases an update touches: those of its files, and those of a source it moves.
    Two releases of one name are two releases. flux holds the releases of the other files only: one that
    reads like a changed one is still its own."""
    sources = {(d["kind"], meta(d)[1]) for d in changed if d["kind"] in ("HelmRepository", "OCIRepository")}
    out = [d for d in changed if d["kind"] == "HelmRelease"]
    for release in flux["HelmRelease"]:
        spec = mapping(release.get("spec"))
        ref = mapping(spec.get("chartRef") or mapping(mapping(spec.get("chart")).get("spec")).get("sourceRef"))
        if (ref.get("kind"), ref.get("name")) in sources:
            out.append(release)
    return out


def matches(pattern, name):
    """Kustomize reads a target's kind and name as patterns. One that is not is taken to match."""
    try:
        return pattern is None or re.fullmatch(str(pattern), str(name)) is not None
    except re.error:
        return True


def reaches(tree, folder, entry, kind, name):
    """Whether a patch entry of the kustomization in folder may change the object kind/name."""
    entry = entry if isinstance(entry, dict) else {("patch" if "\n" in str(entry) else "path"): entry}
    if target := mapping(entry.get("target")):
        return matches(target.get("kind"), kind) and matches(target.get("name"), name)
    try:
        body = entry.get("patch")
        if body is None:
            path = (tree / folder / str(entry["path"])).resolve()
            if not path.is_relative_to(tree.resolve()):
                return True
            body = path.read_text(encoding="utf-8")
        docs = [d for d in yaml.load_all(body, Loader=rendered_proof.Loader) if d is not None]
    except (KeyError, OSError, ValueError, yaml.YAMLError):
        return True
    return not docs or any(
        not isinstance(d, dict) or not d.get("kind") or d["kind"] == kind and meta(d)[1] == name for d in docs)


def doubts(tree, releases, objects, unreadable, flux, plain=()):
    """Why the cluster may get something else than the render of releases and their sources, and
    than the plain manifests an update changes."""
    out, targets = set(), {(d["kind"], meta(d)[1]) for d in plain}
    for release in releases:
        spec, name = mapping(release.get("spec")), meta(release)[1]
        chart = mapping(mapping(spec.get("chart")).get("spec"))
        ref = mapping(spec.get("chartRef") or chart.get("sourceRef"))
        targets |= {("HelmRelease", name), (ref.get("kind"), ref.get("name"))}
        if spec.get("valuesFrom"):
            out.add("a release reads values from a ConfigMap or a Secret")
        if mapping(spec.get("upgrade")).get("preserveValues"):
            out.add("a release keeps values from its last install, which this page cannot know")
        if spec.get("postRenderers"):
            out.add("a release edits the chart's output in a way this script does not apply")
        if chart.get("valuesFile") or chart.get("valuesFiles"):
            out.add("a release picks another settings file of its chart")
        source_specs = [d.get("spec") for d in flux.get(ref.get("kind"), []) if meta(d)[1] == ref.get("name")]
        if "${" in rendered_proof.text([spec, source_specs]):
            out.add("Flux fills in a ${variable} that this script does not know")
        if any(meta(d)[1] == name and not ({"chart", "chartRef"} & set(mapping(d.get("spec"))))
               for d in flux["HelmRelease"]):
            out.add("another file of the repository overrides part of this release, and this page does not apply it")
    if not targets:
        return out
    if any(str(name) in text for _, name in targets for text in unreadable):
        out.add("a file that may concern this update cannot be read")
    for path, doc in objects:
        kustomize = (pathlib.PurePosixPath(path).name in KUSTOMIZATIONS
                     or str(doc.get("apiVersion", "")).startswith("kustomize.config.k8s.io"))
        if not kustomize and not str(doc.get("apiVersion", "")).startswith("kustomize.toolkit.fluxcd.io"):
            continue
        layer = doc if kustomize else mapping(doc.get("spec"))
        if any(layer.get(k) for k in ("replacements", "transformers", "images", "namePrefix", "nameSuffix")):
            out.add("a kustomization of the repository renames or rewrites objects, which this page does not apply")
        folder = pathlib.PurePosixPath(path).parent if kustomize else str(layer.get("path") or ".")
        entries = [e for k in ("patches", "patchesStrategicMerge", "patchesJson6902") for e in layer.get(k) or []]
        if any(reaches(tree, folder, e, kind, name) for e in entries for kind, name in targets):
            out.add("another file of the repository modifies what this update changes, and this page does not apply that modification")
    return out


def blanked(base, head):
    """Whether the comparison blanks a value that differs between two sides: a change it hides."""
    def objects(side):
        out = {}
        for path in sorted(rendered_proof.files(side)):
            if path.suffix in (".yaml", ".yml"):
                relative = path.relative_to(side).as_posix()
                for _, doc in rendered_proof.documents(path):
                    if rendered_proof.is_object(doc):
                        key = rendered_proof.identity(rendered_proof.scrub(doc), relative)
                        out.setdefault(key, []).append((relative.startswith("_helm/"), doc))
        return out

    before, after = objects(base), objects(head)
    for key in set(before) & set(after):
        for (helm, a), (_, b) in zip(before[key], after[key]):
            shown = {path for path, _, _ in rendered_proof.differences(rendered_proof.scrub(a), rendered_proof.scrub(b))}
            # A chart's checksum annotation sums what is compared itself.
            if any(path not in shown and not (helm and "[checksum/" in path)
                   for path, _, _ in rendered_proof.differences(a, b)):
                return True
    return False


def render(tree, paths, helm, out):
    """One side of an update: its changed manifests as written, and the charts it touches."""
    (out / "_helm").mkdir(parents=True)
    changed, copied = [], set()
    for name in paths:
        path = tree / name
        # A link, or a file behind one, is not read: the proof lists it as not compared.
        if not path.is_file() or path.resolve() != tree.resolve() / name:
            continue
        if path.name in KUSTOMIZATIONS:
            raise NotRendered("it changes a kustomization, which this script does not build")
        (out / name).parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(path, out / name)
        copied.add(name)
        changed += documents(path)
    if any(d["kind"] == "Kustomization" and d["apiVersion"].startswith("kustomize.config.k8s.io") for d in changed):
        raise NotRendered("it changes a kustomization, which this script does not build")
    objects, unreadable = scan(tree)
    flux = flux_objects(objects)
    releases = touched(changed, flux_objects([(path, doc) for path, doc in objects if path not in copied]))
    crds = {}
    for release in releases:
        text = helm.template(release, flux)
        # The comparison reads an object that changes file as removed and added, so a render goes to the
        # file of its release's name, whatever its place among those of one side. Namesakes share it.
        named = hashlib.sha256(json.dumps(meta(release), default=str).encode()).hexdigest()[:16]
        with (out / "_helm" / f"{named}.yaml").open("a", encoding="utf-8") as f:
            f.write("\n---\n" + text)
        # What --include-crds adds is the chart's crds/ folder, which update() writes as Flux applies it.
        plain_render = objects_of(text, out / "_helm")
        policy = mapping(mapping(release.get("spec")).get("upgrade")).get("crds")
        for key, doc in objects_of(helm.template(release, flux, crds=True), out / "_helm").items():
            if key in plain_render or doc["kind"] != "CustomResourceDefinition":
                continue
            # Two releases may ship one definition: the policy that applies most is the one that counts.
            if key not in crds or strength(policy) > strength(crds[key][0]):
                crds[key] = (policy, doc)
    # The comparison reads which release takes which source from the releases themselves.
    unchanged = releases[sum(d["kind"] == "HelmRelease" for d in changed):]  # those of no copied file
    (out / "_helm" / "releases.yaml").write_text(yaml.safe_dump_all(unchanged, sort_keys=False), encoding="utf-8")
    (out / "rendered.txt").write_text("".join(f"{ns or '-'}/{name}\n" for ns, name in map(meta, releases)), encoding="utf-8")
    plain = [d for d in changed if d["kind"] != "HelmRelease"]
    return {"crds": crds, "clusterValues": any(mapping(r.get("spec")).get("valuesFrom") for r in releases),
            "doubts": doubts(tree, releases, objects, unreadable, flux, plain).union(*(helm.reads(r, flux) for r in releases)),
            "generated": any([helm.generates(r, flux, out.parent / f"{out.name}-twice-{n}") for n, r in enumerate(releases)])}


def differing(clone, base, head):
    """The paths that differ between two commits."""
    return [p for p in run("git", "diff", "--name-only", "--no-renames", "-z", base, head, cwd=clone).split("\0") if p]


def manifests(clone, base, head, names):
    """Those of names that are kustomizations, or YAML with a Kubernetes object on either side."""
    out = []
    for name in names:
        if pathlib.PurePosixPath(name).name in KUSTOMIZATIONS:
            out.append(name)
            continue
        if not name.endswith((".yaml", ".yml")):
            continue
        for commit in (base, head):
            shown = subprocess.run(["git", "show", f"{commit}:{name}"], cwd=clone, capture_output=True, check=False).stdout
            if re.search(rb"^kind:", shown, re.M) and re.search(rb"^apiVersion:", shown, re.M):
                out.append(name)
                break
    return out


def update(clone, work, helm, node, names, paths, base, head):
    """Render and compare one update; its proof.json, or the reason there is none."""
    folder = work / "updates" / str(node["number"])
    shutil.rmtree(folder, ignore_errors=True)
    entry = {"number": node["number"], "title": node["title"], "alone": alone(node)}
    try:
        if any(n == "rendered.txt" or n.startswith("_helm/") for n in names):
            raise NotRendered("it changes a file whose path this script uses itself")
        # A pull request rebased as several commits has only its last one here.
        if len(names) != node["changedFiles"]:
            raise NotRendered("its merge commit does not hold all of it")
        found, doubted, crds = {}, set(), []
        for side, commit in (("base", base), ("head", head)):
            run("git", "checkout", "--quiet", "--force", "--detach", commit, cwd=clone)
            facts = render(clone, paths, helm, folder / side)
            doubted |= facts.pop("doubts")
            crds.append(facts.pop("crds"))
            for name, value in facts.items():
                found[name] = found.get(name, False) or value
        for side, docs in zip(("base", "head"), applied(*crds)):
            (folder / side / "_helm" / "crds.yaml").write_text(yaml.safe_dump_all(docs, sort_keys=False), encoding="utf-8")
        if blanked(folder / "base", folder / "head"):
            doubted.add("a value that changes by itself, such as a certificate, differs and is not compared")
        report = rendered_proof.proof(folder / "base", folder / "head", base, head, names)
        (folder / "proof.json").write_text(json.dumps(report), encoding="utf-8")
        entry.update(found, head=head, doubts=sorted(doubted))
    except NotRendered as err:
        entry["notRendered"] = str(err)
    except rendered_proof.Unproven:
        entry["notRendered"] = "its manifests are not plain YAML, or not in a shape the comparison reads"
    except Exception as err:  # one odd update must not stop the run, and the text may hold a value
        entry["notRendered"] = f"this script failed on it ({type(err).__name__})"
    return entry


def no_manifest(node, clone, base, head):
    """Whether GitHub's list of the pull request's files shows that none is a manifest."""
    if node["files"]["pageInfo"]["hasNextPage"]:
        return False
    paths = [f["path"] for f in node["files"]["nodes"]
             if f["path"].endswith((".yaml", ".yml")) or pathlib.PurePosixPath(f["path"]).name in KUSTOMIZATIONS]
    # A file that is not there now cannot be read, so it may have been one.
    there = all(subprocess.run(["git", "cat-file", "-e", f"{head}:{p}"], cwd=clone, capture_output=True, check=False).returncode == 0
                for p in paths)
    return there and not manifests(clone, base, head, paths)


def collect(nodes, clone, work, helm, limit):
    """The last updates that touch a manifest, at most limit, and how many of the same period do not."""
    entries, elsewhere = [], 0
    for node in nodes:
        commit = node.get("mergeCommit")
        if not commit or not commit["parents"]["nodes"]:
            continue
        parent, head = commit["parents"]["nodes"][0], commit["oid"]
        base, before = parent["oid"], parent["associatedPullRequests"]
        # A rebase merge leaves the pull request's own commits below the last one: where it began
        # is not known, so neither is what it touched.
        rebased = any(p["number"] == node["number"] for p in before["nodes"])
        if rebased or before["pageInfo"]["hasNextPage"]:
            if rebased and no_manifest(node, clone, base, head):
                elsewhere += 1
                continue
            why = ("it was rebased as several commits, so what it changed is not known" if rebased else
                   "its parent commit belongs to too many pull requests to tell whether it was rebased")
            entry = {"number": node["number"], "title": node["title"], "alone": alone(node), "notRendered": why}
        else:
            names = differing(clone, base, head)
            paths = manifests(clone, base, head, names)
            if not paths:
                elsewhere += 1
                continue
            entry = update(clone, work, helm, node, names, paths, base, head)
        entries.append(entry)
        print(f"{len(entries)}/{limit} #{node['number']}: {entry.get('notRendered', 'rendered')}", file=sys.stderr)
        if len(entries) == limit:
            break
    return entries, elsewhere


def ours(path):
    """Whether path is in a checkout of the repository this script is part of."""
    return any((p / ".git").exists() and (p / "go.mod").is_file()
               and "module github.com/Smana/maku\n" in (p / "go.mod").read_text(encoding="utf-8", errors="replace")
               for p in (path, *path.parents))


def main():
    parser = argparse.ArgumentParser(description="Render a public repository's last merged Renovate updates.")
    parser.add_argument("repository", metavar="OWNER/NAME")
    parser.add_argument("--updates", type=int, default=50, choices=range(1, 51), metavar="1..50")
    parser.add_argument("--author", default="app/renovate", help="who opens the updates, as GitHub's search names it")
    parser.add_argument("--work", type=pathlib.Path, required=True, help="a directory of its own, outside this repository")
    args = parser.parse_args()
    if not re.fullmatch(r"[A-Za-z0-9-]+/[A-Za-z0-9._-]+", args.repository):
        parser.error("the repository is OWNER/NAME")
    if not args.author.startswith("app/"):
        parser.error("--author is a bot, as app/NAME: for a person, what merged alone cannot be told")
    work = args.work.resolve()
    if ours(work):
        parser.error("--work is a directory outside this repository")
    if json.loads(run("gh", "repo", "view", args.repository, "--json", "visibility"))["visibility"] != "PUBLIC":
        print("refused: the repository is not public", file=sys.stderr)
        return 1
    work.mkdir(parents=True, exist_ok=True)
    clone, helm = work / "clone", Helm(work)
    if clone.is_dir():
        run("git", "fetch", "--quiet", "origin", cwd=clone)
    else:
        run("git", "clone", "--quiet", "--no-checkout", f"https://github.com/{args.repository}", str(clone))
    entries, elsewhere = collect(merged(args.repository, args.author), clone, work, helm, args.updates)
    (work / "updates.json").write_text(json.dumps(
        {"repository": args.repository, "elsewhere": elsewhere, "kubeVersion": helm.kube_version(), "updates": entries}, indent=1), encoding="utf-8")
    print(f"next: go run ./hack/update-report {work} > {work}/report.md", file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main())
