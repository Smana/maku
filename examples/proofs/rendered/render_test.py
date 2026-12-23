#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Tests of render.py, with a fake helm on PATH: python3 render_test.py"""
import json
import os
import pathlib
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

import render

HERE = pathlib.Path(__file__).resolve().parent

# Pulls the chart that HELM_CHARTS holds under its name, or under <name>-<version>, and not "missing".
# Its template echoes its arguments and values as a ConfigMap, and fails for the chart "broken".
HELM = """#!/usr/bin/env python3
import io, json, os, sys, tarfile
args = sys.argv[1:]
def pack(name, files):
    data = io.BytesIO()
    with tarfile.open(fileobj=data, mode="w:gz") as archive:
        for path, body in files.items():
            body = pack("sub", body) if isinstance(body, dict) else body.encode()
            entry = tarfile.TarInfo(name + "/" + path)
            entry.size = len(body)
            archive.addfile(entry, io.BytesIO(body))
    return data.getvalue()
if args[0] == "pull":
    open(os.environ["HELM_LOG"], "a").write(json.dumps(args) + "\\n")
    name, version = args[1], args[args.index("--version") + 1]
    if name == "missing":
        sys.exit("Error: hunter2")
    charts = json.loads(os.environ["HELM_CHARTS"])
    files = charts.get(name + "-" + version) or charts.get(name) or {"templates/a.yaml": "a: 1"}
    with open(os.path.join(args[args.index("--destination") + 1], name + "-" + version + ".tgz"), "wb") as out:
        out.write(pack(name, files))
    sys.exit()
values = open(args[args.index("--values") + 1]).read()
open(os.environ["HELM_LOG"], "a").write(json.dumps(args) + "\\n")
if os.path.basename(args[2]).startswith("broken-"):
    sys.exit("Error: cannot use " + values)
data = {"args": " ".join(a for a in args if not a.endswith("values.yaml")), "values": values}
print(json.dumps({"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "out"}, "data": data}))
"""
REPO = """
apiVersion: source.toolkit.fluxcd.io/v1
kind: HelmRepository
metadata: {name: demo, namespace: a}
spec: {url: "https://charts.example"}
"""
OPS = """'[{"op": "add", "path": "/spec/values", "value": {"admin": true}}]'"""
SM = "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata: {name: app, namespace: a}\nspec: {values: {admin: true}}\n"
K, P, F, C = "apps/kustomization.yaml", "apps/p.yaml", "apps/f.yaml", "apps/c/kustomization.yaml"
KUSTOMIZE = "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\n"
COMPONENT = "apiVersion: kustomize.config.k8s.io/v1alpha1\nkind: Component\n"
FLUX = "apiVersion: kustomize.toolkit.fluxcd.io/v1\nkind: Kustomization\nmetadata: {name: f}\n"


def target(of, field="patches"):
    return f"{field}: [{{target: {of}, patch: {OPS}}}]\n"


def flux(spec):
    return {F: FLUX + "spec: {path: ./apps, %s}\n" % spec.strip()}


REACHING = target("{kind: HelmRelease}")
# Files that leave a release beside them out.
LEFT_OUT = {
    "a target of the release": {K: target("{kind: HelmRelease, name: app}")},
    "a target of another release": {K: target("{kind: HelmRelease, name: other}")},
    "a target of a repository": {K: target("{kind: HelmRepository}")},
    "a target of a Flux Kustomization, which may patch": {K: target("{kind: Kustomization}")},
    "a kind in lower case": {K: target("{kind: helmrelease}")},
    "a kind that is a pattern": {K: target("{kind: 'Helm.*'}")},
    "a kind that is an alternation": {K: target("{kind: Deployment|HelmRelease}")},
    "a kind with a flag": {K: target("{kind: '(?i)deployment'}")},
    "an empty kind": {K: target("{kind: ''}")},
    "a null kind": {K: target("{kind: null}")},
    "a name alone": {K: target("{name: other}")},
    "a group and a version": {K: target("{group: apps, version: v1}")},
    "a selector alone": {K: target("{labelSelector: a=b}")},
    "an unknown key in a target": {K: target("{kind: Deployment, other: 1}")},
    "a kind in two spellings": {K: target("{kind: Deployment, Kind: HelmRelease}")},
    "a target in another case": {K: target("{kind: Deployment}").replace("target", "Target")},
    "a target in two spellings": {K: target("{kind: Deployment}, Target: {kind: HelmRelease}")},
    "options, which may change a kind": {K: target("{kind: ConfigMap}, options: {allowKindChange: true}")},
    "no target, and a file": {K: "patches: [{path: p.yaml}]\n", P: SM},
    "no target, and a body of another kind": {K: "patches: [{patch: '{kind: Deployment, metadata: {name: d}}'}]\n"},
    "no target, and an encrypted file": {K: "patches: [{path: p.yaml}]\n", P: "kind: ENC[x]\nmetadata: {name: 'ENC[x]'}\nsops: {mac: x}\n"},
    "patchesStrategicMerge": {K: "patchesStrategicMerge: [p.yaml]\n", P: SM},
    "patchesJson6902": {K: target("{kind: HelmRelease}", "patchesJson6902")},
    "patches that are no list": {K: "patches: {kind: HelmRelease}\n"},
    "a key in another case": {K: "Namespace: a\n"},
    "a key in capitals": {K: "PATCHES: []\n"},
    "namePrefix": {K: "namePrefix: p-\n"},
    "nameSuffix": {K: "nameSuffix: -s\n"},
    "images, which rewrites values.containers": {K: "images: [{name: nginx, newTag: '9'}]\n"},
    "replacements": {K: "replacements: [{path: r.yaml}]\n"},
    "transformers": {K: "transformers: [t.yaml]\n"},
    "configurations": {K: "commonAnnotations: {admin: 'true'}\nconfigurations: [c.yaml]\n"},
    "vars": {K: "vars: [{name: X}]\n"},
    "an unknown key": {K: "somethingNew: 1\n"},
    "labels.fields": {K: "labels: [{pairs: {admin: 'true'}, fields: [{path: spec/values, kind: HelmRelease, create: true}]}]\n"},
    "a component outside DIRS": {K: "components: [../lib/c]\n", "lib/c/kustomization.yaml": COMPONENT + REACHING},
    "a component that patches": {K: "components: [c]\n", C: COMPONENT + REACHING},
    "a file named kustomization.yml": {"apps/b/kustomization.yml": REACHING},
    "a file named Kustomization": {"apps/b/Kustomization": REACHING},
    "a kustomization.yaml that says Flux": {K: FLUX.replace("metadata: {name: f}\n", "") + REACHING},
    "a kustomization.yaml that is a Flux object": {K: FLUX + "spec: {}\n"},
    "a kustomization.yaml that says both": {K: FLUX + "apiversion: kustomize.config.k8s.io/v1beta1\nspec: {}\n"},
    "a second document": {K: "resources: [r.yaml]\n---\n" + REACHING},
    "a component in a file of another name": {F: COMPONENT + REACHING},
    "an apiVersion in another case": {F: KUSTOMIZE.replace("apiVersion", "APIVersion") + "resources: []\n"},
    "a Flux patch": flux(REACHING),
    "a Flux postBuild": flux("postBuild: {substitute: {a: b}}"),
    "Flux images": flux("images: [{name: nginx}]"),
    "a Flux namePrefix": flux("namePrefix: p-"),
    "a Flux nameSuffix": flux("nameSuffix: -s"),
    "a Flux component it does not find": flux("components: [c]"),
    "an unknown Flux key": flux("somethingNew: 1"),
    "a Flux key in another case": flux("Prune: true"),
    "a Flux spec in another case": {F: FLUX + "spec: {}\nSpec: {patches: []}\n"},
    "a Flux apiVersion in another case": {F: FLUX.replace("apiVersion", "apiversion") + "spec: {}\n"},
    "a Flux Kustomization in JSON": {"apps/f.json": '{"apiVersion": "kustomize.toolkit.fluxcd.io/v1", "kind": "Kustomization", "spec": {"postBuild": {}}}'},
    "a JSON file that cannot be read": {"apps/f.json": '{"a": "\\ud83d\\ude00"}'},
    "a list of an unknown kind": {F: "apiVersion: x/v1\nkind: FooList\nitems: []\n"},
}
# Files that do not.
HARMLESS = {
    "every harmless key": {
        K: KUSTOMIZE + "metadata: {name: k}\nresources: [r.yaml]\nbases: []\ncomponents: [c]\nnamespace: a\n"
        "configMapGenerator: [{name: c}]\nsecretGenerator: [{name: s}]\ngeneratorOptions: {}\n"
        "commonLabels: {a: b}\ncommonAnnotations: {a: b}\nsortOptions: {order: fifo}\nbuildMetadata: [managedByLabel]\n"
        "labels: [{pairs: {a: b}, includeSelectors: true, includeTemplates: true}]\npatches:\n", C: COMPONENT},
    "every harmless Flux key": {C: COMPONENT, **flux(
        "interval: 1m, retryInterval: 1m, timeout: 1m, prune: true, deletionPolicy: Delete, wait: true, force: false, "
        "suspend: false, sourceRef: {kind: GitRepository, name: x}, healthChecks: [], healthCheckExprs: [], dependsOn: [], "
        "serviceAccountName: x, kubeConfig: {}, targetNamespace: a, commonMetadata: {labels: {a: b}}, "
        "decryption: {provider: sops}, ignoreMissingComponents: true, components: [c]")},
    "a target of another kind": {K: target("{kind: Deployment}")},
    "a target with every key": {K: target("{group: apps, version: v1, kind: Deployment, name: '.*', namespace: a, labelSelector: a=b, annotationSelector: c=d}")},
    "a patch file, which it does not read": {K: "patches: [{path: p, target: {kind: Deployment}}]\n", "apps/p": "a: 1\na: 2\n"},
    "patchesJson6902 of another kind": {K: target("{kind: Deployment}", "patchesJson6902")},
    "a Flux patch of another kind": flux(target("{kind: Deployment}")),
    "another tool's Component": {F: "apiVersion: backstage.io/v1alpha1\nkind: Component\nspec: {patches: [x]}\n"},
}


def release(name="app", namespace="a", chart="demo", version="1.0.0", source="", spec="", of=""):
    return f"""
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {{name: {name}, namespace: {namespace}}}
spec:
  chart: {{spec: {{chart: {chart}, version: {version}, sourceRef: {{kind: HelmRepository, name: demo{source}}}{of}}}}}
  {spec}
"""


class Render(unittest.TestCase):
    def render(self, files, dirs=("apps",), links=(), apis="", charts=None, kube=""):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        tmp = pathlib.Path(self.tmp.name)
        (tmp / "bin").mkdir()
        (tmp / "bin" / "helm").write_text(HELM, encoding="utf-8")
        (tmp / "bin" / "helm").chmod(0o755)
        for path, body in files.items():
            file = tmp / "tree" / path
            file.parent.mkdir(parents=True, exist_ok=True)
            file.write_text(body, encoding="utf-8")
        for path, target in links:
            (tmp / "tree" / path).symlink_to(target)
        self.out, self.log = tmp / "out", tmp / "helm.log"
        env = {**os.environ, "PATH": f"{tmp / 'bin'}{os.pathsep}{os.environ['PATH']}", "HELM_LOG": str(self.log),
               "PYTHONDONTWRITEBYTECODE": "1", "API_VERSIONS": apis, "KUBE_VERSION": kube, "HELM_CHARTS": json.dumps(charts or {})}
        return subprocess.run([sys.executable, str(HERE / "render.py"), str(tmp / "tree"), str(self.out), str(tmp / "cache"), *dirs],
                              env=env, capture_output=True, text=True, check=False)

    def seen(self):
        return (self.out / "rendered.txt").read_text(encoding="utf-8").split()

    def helm_calls(self, verb="template"):
        lines = self.log.read_text(encoding="utf-8").splitlines() if self.log.exists() else []
        return [line for line in lines if json.loads(line)[0] == verb]

    def test_two_releases_of_one_name_keep_both_outputs(self):
        run = self.render({"apps/repo.yaml": REPO, "apps/staging.yaml": release(version="1.0.0"),
                           "apps/production.yaml": release(version="2.0.0")})
        self.assertEqual(run.returncode, 0, run.stderr)
        self.assertIn("demo-1.0.0.tgz", (self.out / "apps/staging.yaml.helm-1.yaml").read_text())
        self.assertIn("demo-2.0.0.tgz", (self.out / "apps/production.yaml.helm-1.yaml").read_text())
        self.assertEqual(self.seen(), ["a/app"])

    def test_several_documents_in_one_file_and_one_render_per_input(self):
        run = self.render({"apps/all.yaml": REPO + "---" + release() + "---" + release("two"), "apps/copy.yaml": release()})
        self.assertEqual(run.returncode, 0, run.stderr)
        self.assertTrue((self.out / "apps/all.yaml.helm-2.yaml").is_file())
        self.assertTrue((self.out / "apps/all.yaml.helm-3.yaml").is_file())
        self.assertEqual((self.seen(), len(self.helm_calls())), (["a/app", "a/two"], 2))
        self.assertEqual(len(self.helm_calls("pull")), 1)  # one chart, scanned and rendered from one archive

    def test_a_release_that_is_not_fully_understood_is_left_out(self):
        others = {
            "chartRef": "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata: {name: app, namespace: a}\nspec: {chartRef: {kind: OCIRepository, name: x}}",
            "valuesFrom": release(spec="valuesFrom: [{kind: ConfigMap, name: v}]"),
            "postRenderers": release(spec="postRenderers: []"),
            "valuesFiles": release(of=", valuesFiles: [values.yaml]"),
            "another repository": release(source=", namespace: elsewhere"),
            "a git source": release().replace("kind: HelmRepository", "kind: GitRepository"),
            "encrypted with SOPS": release() + "sops: {mac: x}",
            "no version": release().replace("version: 1.0.0, ", ""),
            "a flag as chart": release(chart="--post-renderer=x"),
            "a spec without a chart": "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata: {name: app, namespace: a}\nspec: {interval: 1m}",
        }
        for why, body in others.items():
            with self.subTest(why):
                run = self.render({"apps/repo.yaml": REPO, "apps/staging.yaml": release(), "apps/other.yaml": body})
                self.assertEqual(run.returncode, 0, run.stderr)
                self.assertFalse((self.out / "apps/other.yaml.helm-1.yaml").exists())
                self.assertEqual(self.seen(), [])  # the rendered one does not vouch for the other

    def test_every_repository_of_the_name_has_one_http_url(self):
        other = REPO.replace("charts.example", "other.example")
        for repo in (REPO.replace("https://", "oci://"), "", REPO + "---" + other, REPO + "---" + other.replace("namespace: a", "namespace: b"),
                     REPO + "---" + REPO + "sops: {mac: x}\n", REPO.replace("example", "${domain}")):
            with self.subTest(repo):
                self.assertEqual(self.alone({"apps/repo.yaml": repo}, release(source=", namespace: a")), [])
        # As Flux does, a source that names no namespace is looked for in the release's.
        run = self.render({"apps/repo.yaml": REPO, "apps/r.yaml": release(namespace="b")})
        self.assertEqual((run.returncode, self.seen()), (0, []), run.stderr)
        self.assertEqual(self.alone({"apps/again.yaml": REPO.replace("namespace: a", "namespace: b")}), ["a/app"])

    def test_every_file_is_copied_and_no_link_followed(self):
        run = self.render({"apps/kustomization.yaml": "resources: []", "apps/a.yml": "a: 1", "apps/b.json": "{}",
                           "apps/c": "x", "outside/o.yaml": "a: 1"}, links=[("apps/d", "../outside")])
        self.assertEqual(run.returncode, 0, run.stderr)
        self.assertEqual(sorted(str(p.relative_to(self.out)) for p in self.out.rglob("*") if p.is_file()),
                         ["apps/a.yml", "apps/b.json", "apps/c", "apps/d.symlink", "apps/kustomization.yaml", "rendered.txt"])
        self.assertEqual((self.out / "apps/d.symlink").read_text(), "../outside")

    def alone(self, extra, app=release()):
        """The names vouched for when extra files lie beside one release, a/app."""
        run = self.render({"apps/repo.yaml": REPO, "apps/r.yaml": app, **extra})
        self.assertEqual(run.returncode, 0, run.stderr)
        self.assertEqual((self.out / "apps/r.yaml.helm-1.yaml").exists(), "a/app" in self.seen())
        return self.seen()

    def test_what_may_change_a_release_leaves_it_out(self):
        for why, files in LEFT_OUT.items():
            with self.subTest(why):
                self.assertEqual(self.alone(files), [])

    def test_what_is_known_to_be_harmless_does_not(self):
        for why, files in HARMLESS.items():
            with self.subTest(why):
                self.assertEqual(self.alone(files), ["a/app"])

    def test_a_duplicate_key_fails_and_names_the_file(self):
        for why, files in {
                "a manifest": {"apps/x.yaml": "hunter2: 1\nhunter2: 2"},
                "a Kustomization": {"apps/x/Kustomization": "hunter2: 1\nhunter2: 2"},
                "a JSON file": {"apps/x.json": '{"hunter2": 1, "hunter2": 2}'}}.items():
            with self.subTest(why):
                run = self.render({"apps/repo.yaml": REPO, **files})
                self.assertEqual(run.returncode, 1, run.stderr)
                self.assertIn("apps/x", run.stderr)
                self.assertNotIn("hunter2", run.stderr)
                self.assertNotIn("Traceback", run.stderr)

    def test_helm_renders_an_upgrade(self):
        self.render({"apps/repo.yaml": REPO, "apps/r.yaml": release()})
        self.assertIn('"--is-upgrade"', self.helm_calls()[0])

    def test_a_substitution_leaves_the_release_out(self):
        self.assertEqual(self.alone({}, release(spec='values: {mode: "${mode}"}')), [])
        self.assertEqual(self.alone({}, release(spec='values: {"${k}": 1}')), [])

    def test_it_says_what_stops_every_release(self):
        for files, want in (
                ({K: "resources: []\nimages: [{name: hunter2}]\n"}, "no release is rendered: apps/kustomization.yaml: images"),
                ({K: target("{kind: Deployment}") + "patchesStrategicMerge: [hunter2]\n"},
                 "no release is rendered: apps/kustomization.yaml: patchesStrategicMerge[0]"),
                (flux("postBuild: {substitute: {a: hunter2}}"), "no release is rendered: apps/f.yaml: spec.postBuild"),
                ({F: FLUX + "Spec: hunter2\n"}, "no release is rendered: apps/f.yaml: Spec"),
                ({"apps/f.json": "{hunter2"}, "no release is rendered: apps/f.json: it cannot be read"),
                ({F: "kind: FooList\nitems: [hunter2]\n"}, "no release is rendered: apps/f.yaml: items")):
            with self.subTest(want):
                run = self.render({"apps/repo.yaml": REPO, "apps/r.yaml": release(), **files})
                self.assertEqual((run.returncode, run.stderr), (0, want + "\n"))

    def test_it_says_which_field_leaves_a_release_out(self):
        for app, want in (
                (release(spec="valuesFrom: [{name: hunter2}]"), "spec.valuesFrom"),
                (release(spec="postRenderers: []"), "spec.postRenderers"),
                (release(spec="upgrade: {preserveValues: true}"), "spec.upgrade.preserveValues"),
                (release(spec="chartRef: {name: hunter2}"), "spec.chartRef"),
                (release(of=", valuesFiles: [hunter2]"), "spec.chart.spec.valuesFiles"),
                (release(spec="values: {password: 'hunter2${x}'}"), 'spec.values holds "${"'),
                (release(spec="values: [hunter2]"), "spec.values"),
                (release(spec="releaseName: hunter2/"), "spec.releaseName"),
                (release().replace("fluxcd.io/v2", "fluxcd.io/hunter2"), "apiVersion"),
                (release() + "sops: {mac: hunter2}\n", "sops"),
                (release(chart="-hunter2"), "spec.chart.spec.chart"),
                (release().replace("kind: HelmRepository", "kind: hunter2"), "spec.chart.spec.sourceRef.kind"),
                (release(source="-hunter2"), "spec.chart.spec.sourceRef: no such HelmRepository under the DIRs")):
            with self.subTest(want):
                run = self.render({"apps/repo.yaml": REPO, "apps/r.yaml": app})
                self.assertEqual((run.returncode, run.stderr), (0, f"not rendered: apps/r.yaml (document 1): {want}\n"))
        run = self.render({"apps/repo.yaml": REPO.replace("https", "oci"), "apps/r.yaml": release()})
        self.assertIn("the HelmRepositories of that name do not have one plain http(s) URL", run.stderr)
        run = self.render({"apps/repo.yaml": REPO, "apps/r.yaml": release()})
        self.assertEqual(run.stderr, "")

    def test_a_name_cannot_forge_a_line_or_a_workflow_command(self):
        bad = "apps/a\n::error::x\r##[error]y"
        for files in ({bad + ".yaml": release(spec="valuesFrom: []")}, {bad + ".yaml": "a: [", "apps/r.yaml": release()},
                      {"apps/r.yaml": release(), K: '"\\n::error::x ##[error]y": 1\n'}):
            run = self.render({"apps/repo.yaml": REPO, **files})
            self.assertEqual(len(run.stderr.splitlines()), 1, run.stderr)
            self.assertIn("error", run.stderr)
            self.assertNotIn("::", run.stderr)
            self.assertNotIn("##[", run.stderr)

    def test_a_linked_kustomization_may_patch_anything(self):
        run = self.render({"apps/repo.yaml": REPO, "apps/r.yaml": release()}, links=[("apps/kustomization.yaml", "../k.yaml")])
        self.assertEqual((run.returncode, self.seen()), (0, []), run.stderr)

    def test_a_namesake_without_a_namespace_that_is_not_understood(self):
        bare = release().replace(", namespace: a", "").replace("name: demo}", "name: demo, namespace: a}")
        partial = "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata: {name: app%s}\nspec: {interval: 1m}"
        for app, other in ((bare, partial % ", namespace: a"), (release(), partial % "")):
            run = self.render({"apps/repo.yaml": REPO, "apps/r.yaml": app, "apps/o.yaml": other})
            self.assertEqual((run.returncode, self.seen(), self.helm_calls() + self.helm_calls("pull")), (0, [], []), run.stderr)
            self.assertIn("not rendered: apps/r.yaml (document 1): another release of its metadata.name is not\n", run.stderr)
        run = self.render({"apps/repo.yaml": REPO, "apps/r.yaml": release(), "apps/o.yaml": partial % ", namespace: b"})
        self.assertEqual(self.seen(), ["a/app"])

    def test_only_v2_and_no_values_file(self):
        for app in (release().replace("fluxcd.io/v2", "fluxcd.io/v2beta2"), release(of=", valuesFile: v.yaml")):
            self.assertEqual(self.alone({}, app), [])

    def test_two_files_of_one_path_fail(self):
        run = self.render({"apps/l.symlink": "x"}, links=[("apps/l", "y")])
        self.assertEqual(run.returncode, 1, run.stderr)
        self.assertIn("apps/l", run.stderr)
        run = self.render({"apps/x/a.yaml": "a: 1"}, dirs=("apps", "apps/x"))  # one file, named twice
        self.assertEqual(run.returncode, 0, run.stderr)

    def test_api_versions_reach_helm(self):
        self.render({"apps/repo.yaml": REPO, "apps/r.yaml": release()}, apis="a.io/v1 b.io/v1/Kind")
        self.assertIn('"--api-versions", "a.io/v1", "--api-versions", "b.io/v1/Kind"', self.helm_calls()[0])

    def test_the_kubernetes_version_reaches_helm(self):
        files = {"apps/repo.yaml": REPO, "apps/r.yaml": release(spec="upgrade: {preserveValues: false}")}
        run = self.render(files, kube="1.37.0")
        self.assertIn('"--kube-version", "1.37.0"', self.helm_calls()[0])
        self.assertEqual((self.seen(), run.stdout), (["a/app"], "Kubernetes 1.37.0, from KUBE_VERSION\n"))
        run = self.render(files)
        self.assertNotIn("--kube-version", self.helm_calls()[0])
        self.assertEqual(run.stdout, "KUBE_VERSION is not set: helm renders for its own default Kubernetes version\n")

    def test_another_kubernetes_version_is_another_render(self):
        inputs = ["app", "a", "demo", "1.0.0", "https://charts.example", "{}", []]
        with tempfile.TemporaryDirectory() as tmp, mock.patch.object(render, "pull", return_value="demo.tgz"), \
                mock.patch.object(render.subprocess, "run", return_value=mock.Mock(returncode=0, stdout=b"a: 1")) as helm:
            for kube in ("1.36.0", "1.37.0", "1.37.0"):
                render.template([*inputs, kube], pathlib.Path(tmp))
        self.assertEqual(helm.call_count, 2)

    def test_a_helm_failure_fails_and_prints_no_value(self):
        run = self.render({"apps/repo.yaml": REPO, "apps/r.yaml": release(chart="broken", spec="values: {password: hunter2}")})
        self.assertEqual(run.returncode, 1)
        self.assertIn("apps/r.yaml", run.stderr)
        self.assertNotIn("hunter2", run.stdout + run.stderr)

        run = self.render({"apps/repo.yaml": REPO, "apps/r.yaml": release(chart="missing")})
        self.assertEqual((run.returncode, run.stderr),
                         (1, "nothing is proven: apps/r.yaml (document 1): helm pull exited 1; run it locally to read why\n"))

    def scan(self, chart, apis="", app=release()):
        """Why a release of a chart of these files is left out, or None. A text is its one template."""
        chart = {"templates/a.yaml": chart} if isinstance(chart, str) else chart
        run = self.render({"apps/repo.yaml": REPO, "apps/r.yaml": app}, apis=apis, charts={"demo": chart})
        self.assertEqual(run.returncode, 0, run.stderr)
        self.assertEqual(self.seen(), [] if run.stderr else ["a/app"])
        self.assertEqual((self.out / "apps/r.yaml.helm-1.yaml").exists(), not run.stderr)
        before = "not rendered: apps/r.yaml (document 1): spec.chart: what it deploys depends on the cluster: "
        self.assertTrue(run.stderr in ("", before + run.stderr[len(before):]), run.stderr)
        return run.stderr[len(before):-1] or None

    def test_a_chart_that_reads_the_cluster_is_left_out(self):
        has = '{{ if .Capabilities.APIVersions.Has %s }}a: 1{{ end }}'
        for template, want in (
                ('{{ if not (lookup "v1" "Secret" "a" "b") }}a: 1{{ end }}', "lookup"),
                ('{{ $x :=\n  lookup "v1" "Secret" "a" "b" }}', "lookup"),
                ("{{ if gt (int .Release.Revision) 1 }}a: 1{{ end }}", ".Release.Revision"),
                ("{{ with .Release }}{{ .Revision }}{{ end }}", ".Release.Revision"),
                ('{{ get .Release "Rev" }}', ".Release or .Capabilities as a whole"),
                ("{{ .Capabilities | toString }}", ".Release or .Capabilities as a whole"),
                ("{{ range $k, $v := $.Release }}{{ end }}", ".Release or .Capabilities as a whole"),
                (has % '"a.io/v1"', "the API a.io/v1"),
                (has % "`a.io/v1`", "the API a.io/v1"),
                (has % '"monitoring.coreos.com/v1/PodMonitor"', "the API monitoring.coreos.com/v1/PodMonitor"),
                # helm says yes to the first and no to the second, whatever the cluster has.
                (has % '"policy/v1beta1"', "the API policy/v1beta1"),
                (has % '"policy/v1/PodDisruptionBudget"', "the API policy/v1/PodDisruptionBudget"),
                (has % ".Values.api", "an API that is not written out"),
                (has % '(printf "%s/v1" "a.io")', "an API that is not written out"),
                ('{{ "a.io/v1" | .Capabilities.APIVersions.Has }}', "an API that is not written out"),
                ("{{ range .Capabilities.APIVersions }}{{ end }}", "an API that is not written out"),
                ('{{ if contains "-eks-" .Capabilities.KubeVersion.GitVersion }}a: 1{{ end }}', "the text of the Kubernetes version"),
                ('{{ if regexMatch "-(gke|eks)" .Capabilities.KubeVersion.GitVersion }}a: 1{{ end }}', "the text of the Kubernetes version"),
                ('{{ "}}" }}{{ "{{/*" }}{{ lookup "v1" "Pod" "" "" }}{{ "*/}}" }}', "lookup"),
                *((f"{{{{ if {test} }}}}a: 1{{{{ end }}}}", "the text of the Kubernetes version") for test in (
                    'contains "eks" .Capabilities.KubeVersion.GitVersion',
                    'regexMatch "(eks|gke)" .Capabilities.KubeVersion.GitVersion',
                    'eq .Capabilities.KubeVersion.GitVersion "v1.37.0"',
                    'hasSuffix "gke" .Capabilities.KubeVersion.Version',
                    '.Capabilities.KubeVersion.Version | regexMatch "x"',
                    'index (splitList "+" .Capabilities.KubeVersion.Version) 1 | eq "a"',
                    '(semver .Capabilities.KubeVersion.Version).Prerelease',
                    '(.Capabilities.KubeVersion.Version | semver).Metadata')),
                ('{{ $v := .Capabilities.KubeVersion.GitVersion }}a: 1', "the text of the Kubernetes version"),
                ('{{ $v := .Capabilities.KubeVersion.Version }}{{ if contains "eks" $v }}a: 1{{ end }}', "the text of the Kubernetes version"),
                ('{{ if semverCompare "<4" .Capabilities.HelmVersion.Version }}a: 1{{ end }}', "the version of helm"),
                ('{{ if has "a.io/v1" .Capabilities.APIVersions }}a: 1{{ end }}', "the API a.io/v1"),
                ("{{ if has .Values.api .Capabilities.APIVersions }}a: 1{{ end }}", "an API that is not written out"),
                ("{{ lookup", "a template that cannot be read"),
                ('{{ lookup "v1" "Pod" "" "" }}' + has % '"b/v1"' + has % '"a/v1"', "lookup, the API a/v1, the API b/v1")):
            with self.subTest(template):
                self.assertEqual(self.scan(template, "monitoring.coreos.com/v1"), want)

    def test_the_scan_reads_every_file_a_template_can(self):
        reads = '{{ lookup "v1" "Pod" "" "" }}'
        for chart in ({"templates/_helpers.tpl": reads}, {"templates/NOTES.txt": reads}, {"values.yaml": f"a: '{reads}'"},
                      {"files/a.tpl": reads}, {"charts/b/templates/a.yaml": reads}, {"charts/b.tgz": {"templates/a.yaml": reads}},
                      {"charts/b.tgz": {"charts/c.tgz": {"templates/a.yaml": reads}}}):
            with self.subTest(chart):
                self.assertEqual(self.scan({"templates/z.yaml": "a: 1", **chart}), "lookup")
        self.assertEqual(self.scan("{{ tpl .Values.a . }}", app=release(spec="""values: {a: '{{ lookup "v1" "Pod" "" "" }}'}""")), "lookup")
        # The name of an API that is written in the values is a value.
        self.assertEqual(self.scan("a: 1", app=release(spec="""values: {a: '{{ .Capabilities.APIVersions.Has "hunter2/v1" }}'}""")),
                         "an API that is not written out")

    def test_an_ordinary_chart_is_rendered(self):
        self.assertIsNone(self.scan({
            "templates/a.yaml": """{{- /* lookup "v1" and .Release.Revision {{ lookup }} */ -}}
{{- if .Capabilities.APIVersions.Has "monitoring.coreos.com/v1" }}{{ end }}
{{- if (.Capabilities.APIVersions.Has "policy/v1") }}{{ end }}
{{- if $.Capabilities.APIVersions.Has "security.openshift.io/v1" -}}{{ end }}
{{- if .Capabilities.APIVersions.Has "policy/v1beta1/PodSecurityPolicy" }}{{ end }}
{{- if semverCompare ">=1.21-0" .Capabilities.KubeVersion.GitVersion }}{{ end }}
{{- $version := default .Capabilities.KubeVersion.Version .Values.kubeVersion }}
{{- if not (has "monitoring.coreos.com/v1" $.Capabilities.APIVersions) }}{{ end }}
name: {{ printf "%s-%s" .Release.Name (include "b" (dict "Release" .Release "a" "}}")) }} # a lookup, in words
""",
            "values.yaml": "# lookup finds a Secret\nsuffix: -eks\nalert: '{{ $labels.pod }}'\n", "README.md": "Uses {{ .Values.a }}, don't lookup",
            "charts/b.tgz": {"templates/_b.tpl": '{{ define "b" }}b{{ end }}'}}, "monitoring.coreos.com/v1"))

    def test_a_chart_that_reads_the_cluster_on_one_side_only(self):
        charts = {"demo-1.0.0": {"templates/a.yaml": "a: 1"}, "demo-2.0.0": {"templates/a.yaml": '{{ lookup "v1" "Pod" "" "" }}'}}
        for version, want in (("1.0.0", ["a/app"]), ("2.0.0", [])):
            self.render({"apps/repo.yaml": REPO, "apps/r.yaml": release(version=version)}, charts=charts)
            self.assertEqual(self.seen(), want)

    def test_a_namesake_of_a_release_that_reads_the_cluster(self):
        bare = release().replace(", namespace: a", "").replace("name: demo}", "name: demo, namespace: a}")
        run = self.render({"apps/repo.yaml": REPO, "apps/r.yaml": bare, "apps/o.yaml": release(chart="reads")},
                          charts={"reads": {"templates/a.yaml": '{{ lookup "v1" "Pod" "" "" }}'}})
        self.assertEqual((run.returncode, self.seen(), self.helm_calls()), (0, [], []), run.stderr)
        self.assertIn("not rendered: apps/r.yaml (document 1): another release of its metadata.name is not\n", run.stderr)

    def test_invalid_yaml_fails_and_prints_no_value(self):
        for body in ("a: [hunter2", "a: !!int hunter2"):
            run = self.render({"apps/r.yaml": body})
            self.assertEqual(run.returncode, 1)
            self.assertNotIn("hunter2", run.stdout + run.stderr)
            self.assertNotIn("Traceback", run.stderr)


if __name__ == "__main__":
    unittest.main()
