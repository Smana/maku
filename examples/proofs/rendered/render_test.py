#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Tests of render.py, with a fake helm on PATH: python3 render_test.py"""
import os
import pathlib
import subprocess
import sys
import tempfile
import unittest

HERE = pathlib.Path(__file__).resolve().parent

# Echoes its arguments and values as a ConfigMap, and fails for the chart "broken".
HELM = """#!/usr/bin/env python3
import json, os, sys
args = sys.argv[1:]
values = open(args[args.index("--values") + 1]).read()
open(os.environ["HELM_LOG"], "a").write(json.dumps(args) + "\\n")
if args[2] == "broken":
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


# Ways to write a patch, each checked against a real `kustomize build`.
OPS = """'[{"op": "add", "path": "/spec/values", "value": {"admin": true}}]'"""
SM = "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata: {name: web, namespace: a}\nspec: {values: {admin: true}}\n"


def indented(text, width):
    return "".join(" " * width + line + "\n" for line in text.splitlines())


def target(of, field="patches"):
    return f"{field}: [{{target: {of}, patch: {OPS}}}]\n"


LIST = "apiVersion: v1\nkind: List\nitems:\n- " + indented(SM, 2).lstrip()
K = "apps/kustomization.yaml"
P = "apps/p.yaml"
BY_PATH = "patches: [{path: p.yaml}]\n"
# why: (files beside the release, its name)
LEFT_OUT = {
    "control: plain target": ({K: target("{kind: HelmRelease, name: web}")}, "web"),
    "group alternation, name exact": ({K: target("{group: helm.*, name: 'web|api'}")}, "web"),
    "(?i) kind": ({K: target("{kind: '(?i)helmrelease'}")}, "web"),
    "group and version only": ({K: target("{group: helm.toolkit.fluxcd.io, version: v2}")}, "web"),
    "label selector": ({K: target("{labelSelector: app=web}")}, "web"),
    "annotation selector": ({K: target("{annotationSelector: x=y}")}, "web"),
    "key Patches": ({K: target("{kind: HelmRelease}", "Patches")}, "web"),
    "key PATCHES": ({K: target("{kind: HelmRelease}", "PATCHES")}, "web"),
    "key Target, other body": ({K: "patches: [{Target: {kind: HelmRelease}, patch: '{kind: HelmRelease, apiVersion: x/v1, "
                                   "metadata: {name: other}, spec: {values: {admin: true}}}'}]\n"}, "web"),
    "key patchesstrategicmerge": ({K: "patchesstrategicmerge: [p.yaml]\n", P: SM}, "web"),
    "missing patch file": ({K: "patches: [{path: nope.yaml, target: {kind: Deployment}}]\n"}, "web"),
    "patch file outside DIRS": ({K: "patches: [{path: ../outside/p.yaml}]\n", "outside/p.yaml": SM}, "web"),
    "several documents": ({K: BY_PATH, P: "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: d}\n---\n" + SM}, "web"),
    "several documents, SM list": ({K: "patchesStrategicMerge: [p.yaml]\n", P: "---\n" + SM + "---\n"}, "web"),
    "a List as patch": ({K: BY_PATH, P: LIST}, "web"),
    "a List as patchesStrategicMerge": ({K: "patchesStrategicMerge: [p.yaml]\n", P: LIST}, "web"),
    "a HelmReleaseList as patch": ({K: BY_PATH, P: LIST.replace("kind: List", "kind: HelmReleaseList")}, "web"),
    "json6902": ({K: f"patchesJson6902: [{{target: {{kind: HelmRelease, name: web}}, patch: {OPS}}}]\n"}, "web"),
    "component": ({K: "components: [c]\n", "apps/c/kustomization.yaml":
                   "apiVersion: kustomize.config.k8s.io/v1alpha1\nkind: Component\n" + target("{kind: HelmRelease}")}, "web"),
    "a List, inline patch": ({K: "patches:\n- patch: |\n" + indented(LIST, 4)}, "web"),
    "a List, inline patchesStrategicMerge": ({K: "patchesStrategicMerge:\n- |\n" + indented(LIST, 2)}, "web"),
    "key patchesstrategicmerge, inline": ({K: "patchesstrategicmerge:\n- |\n" + indented(SM, 2)}, "web"),
    "labels.fields": ({K: "labels: [{pairs: {admin: 'true'}, fields: [{path: spec/values, kind: HelmRelease, create: true}]}]\n"}, "web"),
    "configurations + commonAnnotations": ({K: "commonAnnotations: {admin: 'true'}\nconfigurations: [c.yaml]\n",
                                            "apps/c.yaml": "commonAnnotations: [{path: spec/values, kind: HelmRelease, create: true}]\n"}, "web"),
    "flags in the middle": ({K: target("{kind: 'Helm(?i)release'}")}, "web"),
    "resource in a file without extension": ({K: "patches: [{path: p}]\n", "apps/p": SM}, "web"),
    "anchored alternation": ({K: target("{kind: HelmRelease, name: '^web$|^api$'}")}, "web"),
    "patch by path, no target, other case": ({K: BY_PATH, P: SM.replace("HelmRelease", "helmrelease")}, "web"),
    "two patches, first renames": ({K: "patches:\n- {target: {kind: HelmRelease, name: web}, options: {allowNameChange: true}, "
                                       "patch: '[{\"op\": \"replace\", \"path\": \"/metadata/name\", \"value\": \"n2\"}]'}\n"
                                       f"- {{target: {{kind: HelmRelease, name: n2}}, patch: {OPS}}}\n"}, "web"),
    "Kustomization in capitals of a base": ({K: "resources: [b]\n", "apps/b/Kustomization": target("{kind: HelmRelease}")}, "web"),
    "key nameprefix, renamed target": ({K: "resources: [b]\n" + target("{kind: HelmRelease, name: p-web}"),
                                        "apps/b/kustomization.yaml": "nameprefix: p-\n"}, "web"),
    "key replacements in capitals": ({K: "Replacements: [{source: {kind: HelmRelease}}]\n"}, "web"),
    # beyond the table
    "images rewrite values.containers": ({K: "images: [{name: nginx, newTag: '9'}]\n"}, "web"),
    "an unknown key": ({K: "helmCharts: [{name: x}]\n"}, "web"),
    "an unknown key in a patch": ({K: "patches: [{target: {kind: Deployment}, patch: '{kind: Deployment}', other: 1}]\n"}, "web"),
    "an unknown key in a target": ({K: "patches: [{target: {kind: Deployment, other: 1}, patch: '{kind: Deployment}'}]\n"}, "web"),
    "a key spelt twice": ({K: "patches: [{target: {kind: Deployment, Kind: HelmRelease}, patch: '{kind: Deployment}'}]\n"}, "web"),
    "a body of no known shape": ({K: "patches: [{target: {kind: Deployment}, patch: x}]\n"}, "web"),
    "operations without a target": ({K: f"patches: [{{patch: {OPS}}}]\n"}, "web"),
    "labels with a field it does not list": ({K: "labels: [{pairs: {a: b}, Fields: []}]\n"}, "web"),
    "an encrypted release": ({}, "web", "sops: {mac: x}\n"),
}
# Kustomize 5.4.3 leaves the release alone, or the key cannot touch it.
VOUCHED = {
    "control: other kind": ({K: target("{kind: Deployment}")}, "web"),
    "name alternation, prefix": ({K: target("{kind: HelmRelease, name: web|api}")}, "web-prod"),
    "name alternation, suffix": ({K: target("{kind: HelmRelease, name: api|web}")}, "my-web"),
    "kind alternation": ({K: target("{kind: Helm|Deployment}")}, "web"),
    "lowercase kind": ({K: target("{kind: helmrelease}")}, "web"),
    "json6902, alternation": ({K: f"patchesJson6902: [{{target: {{kind: HelmRelease, name: 'web|api'}}, patch: {OPS}}}]\n"}, "web-prod"),
    "name list with a dash": ({K: target("{kind: HelmRelease, name: 'api|web'}")}, "web-api"),
    "every harmless key": ({K: "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nmetadata: {name: k}\n"
                               "resources: [r.yaml]\nbases: []\ncomponents: []\nnamespace: a\nnamePrefix: p-\nnameSuffix: -s\n"
                               "configMapGenerator: [{name: c}]\nsecretGenerator: [{name: s}]\ngeneratorOptions: {}\n"
                               "commonLabels: {a: b}\ncommonAnnotations: {a: b}\nsortOptions: {order: fifo}\n"
                               "buildMetadata: [managedByLabel]\nlabels: [{pairs: {a: b}, includeSelectors: true, includeTemplates: true}]\n"}, "web"),
    "another tool's Component": ({"apps/catalog.yaml": "apiVersion: backstage.io/v1alpha1\nkind: Component\nspec: {type: x}\n"}, "web"),
}
FLUX = "apiVersion: kustomize.toolkit.fluxcd.io/v1\nkind: Kustomization\nmetadata: {name: f}\nspec: {path: ./apps, %s}\n"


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
    def render(self, files, dirs=("apps",), links=(), apis=""):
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
               "PYTHONDONTWRITEBYTECODE": "1", "API_VERSIONS": apis}
        return subprocess.run([sys.executable, str(HERE / "render.py"), str(tmp / "tree"), str(self.out), str(tmp / "cache"), *dirs],
                              env=env, capture_output=True, text=True, check=False)

    def seen(self):
        return (self.out / "rendered.txt").read_text(encoding="utf-8").split()

    def helm_calls(self):
        return self.log.read_text(encoding="utf-8").splitlines() if self.log.exists() else []

    def test_two_releases_of_one_name_keep_both_outputs(self):
        run = self.render({"apps/repo.yaml": REPO, "apps/staging.yaml": release(version="1.0.0"),
                           "apps/production.yaml": release(version="2.0.0")})
        self.assertEqual(run.returncode, 0, run.stderr)
        self.assertIn("--version 1.0.0", (self.out / "apps/staging.yaml.helm-1.yaml").read_text())
        self.assertIn("--version 2.0.0", (self.out / "apps/production.yaml.helm-1.yaml").read_text())
        self.assertEqual(self.seen(), ["a/app"])

    def test_several_documents_in_one_file_and_one_render_per_input(self):
        run = self.render({"apps/all.yaml": REPO + "---" + release() + "---" + release("two"), "apps/copy.yaml": release()})
        self.assertEqual(run.returncode, 0, run.stderr)
        self.assertTrue((self.out / "apps/all.yaml.helm-2.yaml").is_file())
        self.assertTrue((self.out / "apps/all.yaml.helm-3.yaml").is_file())
        self.assertEqual((self.seen(), len(self.helm_calls())), (["a/app", "a/two"], 2))

    def test_a_release_that_is_not_fully_understood_is_left_out(self):
        others = {
            "chartRef": "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata: {name: app, namespace: a}\nspec: {chartRef: {kind: OCIRepository, name: x}}",
            "valuesFrom": release(spec="valuesFrom: [{kind: ConfigMap, name: v}]"),
            "postRenderers": release(spec="postRenderers: []"),
            "valuesFiles": release(of=", valuesFiles: [values.yaml]"),
            "another repository": release(source=", namespace: elsewhere"),
            "a git source": release().replace("kind: HelmRepository", "kind: GitRepository"),
            "no version": release().replace("version: 1.0.0, ", ""),
            "a flag as chart": release(chart="--post-renderer=x"),
            "a patch": "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata: {name: app, namespace: a}\nspec: {interval: 1m}",
        }
        for why, body in others.items():
            with self.subTest(why):
                run = self.render({"apps/repo.yaml": REPO, "apps/staging.yaml": release(), "apps/other.yaml": body})
                self.assertEqual(run.returncode, 0, run.stderr)
                self.assertFalse((self.out / "apps/other.yaml.helm-1.yaml").exists())
                self.assertEqual(self.seen(), [])  # the rendered one does not vouch for the other

    def test_a_repository_must_be_the_only_one_and_http(self):
        for repo in (REPO + "---" + REPO, REPO.replace("https://", "oci://"), ""):
            run = self.render({"apps/repo.yaml": repo, "apps/r.yaml": release(source=", namespace: a")})
            self.assertEqual((run.returncode, self.seen(), self.helm_calls()), (0, [], []), run.stderr)
        # As Flux does, a source that names no namespace is looked for in the release's.
        run = self.render({"apps/repo.yaml": REPO, "apps/r.yaml": release(namespace="b")})
        self.assertEqual((run.returncode, self.seen()), (0, []), run.stderr)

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

    def table(self, rows, want):
        for why, (files, name, *extra) in rows.items():
            with self.subTest(why):
                app = release(name).replace("metadata:", "".join(extra) + "metadata:")
                run = self.render({"apps/repo.yaml": REPO, "apps/r.yaml": app, **files})
                self.assertEqual(run.returncode, 0, run.stderr)
                self.assertEqual(self.seen(), want(name))

    def test_what_may_change_a_release_leaves_it_out(self):
        self.table(LEFT_OUT, lambda _: [])

    def test_what_cannot_change_a_release_does_not(self):
        self.table(VOUCHED, lambda name: [f"a/{name}"])

    def test_a_flux_kustomization_is_held_to_its_own_list(self):
        harmless = ("interval: 1m, retryInterval: 1m, timeout: 1m, prune: true, deletionPolicy: Delete, wait: true, force: false, "
                    "suspend: false, sourceRef: {kind: GitRepository, name: x}, healthChecks: [], healthCheckExprs: [], dependsOn: [], "
                    "serviceAccountName: x, kubeConfig: {}, targetNamespace: a, commonMetadata: {labels: {a: b}}, "
                    "decryption: {provider: sops}, ignoreMissingComponents: true, namePrefix: p-, nameSuffix: -s, components: [c]")
        found = {"apps/c/kustomization.yaml": "apiVersion: kustomize.config.k8s.io/v1alpha1\nkind: Component\n"}
        self.table({"harmless": ({"apps/f.yaml": FLUX % harmless, **found}, "web")}, lambda _: ["a/web"])
        self.table({why: ({"apps/f.yaml": FLUX % spec}, "web") for why, spec in {
            "postBuild": "postBuild: {substitute: {a: b}}", "images": "images: [{name: nginx}]",
            "a component it does not find": "components: [c]", "patches": target("{kind: HelmRelease}").strip(),
            "an unknown key": "somethingNew: 1"}.items()}, lambda _: [])

    def test_a_duplicate_key_fails_and_names_the_file(self):
        for why, files in {
                "a release": {"apps/x.yaml": "hunter2: 1\nhunter2: 2"},
                "a patch body": {K: BY_PATH, "apps/x.yaml": "a: 1", P: SM.replace("kind: HelmRelease\n", "kind: HelmRelease\nkind: Deployment\n")},
                "a patch in a file without extension": {K: "patches: [{path: x}]", "apps/x": "hunter2: 1\nhunter2: 2"},
                "an inline patch": {K: "patches: [{patch: '{hunter2: 1, hunter2: 2}'}]"},
                "a JSON file": {"apps/x.json": '{"hunter2": 1, "hunter2": 2}'}}.items():
            with self.subTest(why):
                run = self.render({"apps/repo.yaml": REPO, **files})
                self.assertEqual(run.returncode, 1, run.stderr)
                self.assertRegex(run.stderr, "apps/(x|p|kustomization)")
                self.assertNotIn("hunter2", run.stderr)
                self.assertNotIn("Traceback", run.stderr)

    def test_helm_renders_an_upgrade(self):
        self.render({"apps/repo.yaml": REPO, "apps/r.yaml": release()})
        self.assertIn('"--is-upgrade"', self.helm_calls()[0])

    def test_a_substitution_leaves_the_release_out(self):
        self.assertEqual(self.alone({}, release(spec='values: {mode: "${mode}"}')), [])
        self.assertEqual(self.alone({}, release(spec='values: {"${k}": 1}')), [])
        self.assertEqual(self.alone({"apps/repo.yaml": REPO.replace("example", "${domain}")}), [])

    def test_a_patch_that_can_reach_a_release_leaves_it_out(self):
        patch = "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata: {name: other, namespace: a}\nspec: {values: {admin: true}}"
        inline = "patches: [{target: {kind: HelmRelease, name: app}, patch: '[{op: add, path: /spec/values, value: {}}]'}]"
        reaching = {
            "an inline patch": {"apps/kustomization.yaml": inline},
            "a target and a file": {"apps/kustomization.yaml": "patches: [{path: v.yaml, target: {kind: HelmRelease, name: app}}]",
                                    "apps/v.yaml": patch},
            "a name that matches": {"apps/kustomization.yaml": "patches: [{target: {name: 'a.*'}, patch: x}]"},
            "a name it cannot read": {"apps/kustomization.yaml": "patches: [{target: {name: '[[:alpha:]]+'}, patch: x}]"},
            "a selector alone": {"apps/kustomization.yaml": "patches: [{target: {labelSelector: a=b}, patch: x}]"},
            "names that are prefixed": {"apps/kustomization.yaml": "namePrefix: p-\npatches: [{target: {name: p-app}, patch: x}]"},
            "a file that is missing": {"apps/kustomization.yaml": "patches: [{path: ../outside.yaml}]"},
            "a body without a target": {"apps/kustomization.yaml": "patchesStrategicMerge: [p.yaml]",
                                        "apps/p.yaml": "kind: HelmRelease\nmetadata: {name: app}"},
            "an inline merge": {"apps/kustomization.yaml": "patchesStrategicMerge: ['{kind: HelmRelease, metadata: {name: app}}']"},
            "json6902": {"apps/kustomization.yaml": "patchesJson6902: [{target: {kind: HelmRelease, name: app}, path: p.json}]"},
            "replacements": {"apps/kustomization.yaml": "replacements: [{path: r.yaml}]"},
            "transformers": {"apps/kustomization.yaml": "transformers: [t.yaml]"},
            "vars": {"apps/c/kustomization.yml": "vars: [{name: X}]"},
            "a component": {"apps/c.yaml": "apiVersion: kustomize.config.k8s.io/v1alpha1\nkind: Component\n" + inline},
            "a file named Kustomization": {"apps/c/Kustomization": inline},
            "a Flux patch": {"apps/f.yaml": "apiVersion: kustomize.toolkit.fluxcd.io/v1\nkind: Kustomization\nmetadata: {name: f}\nspec: {" + inline + "}"},
            "a patched repository": {"apps/kustomization.yaml": "patches: [{target: {kind: HelmRepository}, patch: x}]"},
        }
        for why, files in reaching.items():
            with self.subTest(why):
                self.assertEqual(self.alone(files), [])

    def test_a_linked_kustomization_may_patch_anything(self):
        run = self.render({"apps/repo.yaml": REPO, "apps/r.yaml": release()}, links=[("apps/kustomization.yaml", "../k.yaml")])
        self.assertEqual((run.returncode, self.seen()), (0, []), run.stderr)

    def test_a_patch_of_something_else_does_not(self):
        body = "patch: '{kind: Deployment}'"
        for body in (f"patches: [{{target: {{kind: Deployment}}, {body}}}]",
                     f"patches: [{{target: {{kind: HelmRelease, name: ap}}, {body}}}, {{target: {{kind: HelmRepository, name: other}}, {body}}}]",
                     "patches: [{patch: '{kind: Deployment, metadata: {name: app}}'}]",
                     "patches: [{patch: '{kind: HelmRelease, metadata: {name: other}}'}]",
                     "patches: []\nresources: [r.yaml]"):
            with self.subTest(body):
                self.assertEqual(self.alone({"apps/kustomization.yaml": body}), ["a/app"])

    def test_a_patch_in_an_overlay_reaches_a_release_without_a_namespace(self):
        base = release().replace(", namespace: a", "").replace("name: demo}", "name: demo, namespace: a}")
        overlay = "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata: {name: app, namespace: a}\nspec: {values: {admin: true}}"
        run = self.render({"apps/repo.yaml": REPO, "apps/base/r.yaml": base, "apps/base/kustomization.yaml": "namespace: a\nresources: [r.yaml]",
                           "apps/prod/patch.yaml": overlay, "apps/prod/kustomization.yaml": "patches: [{path: patch.yaml}]"})
        self.assertEqual((run.returncode, self.seen(), self.helm_calls()), (0, [], []), run.stderr)

    def test_a_namesake_without_a_namespace_that_is_not_understood(self):
        bare = release().replace(", namespace: a", "").replace("name: demo}", "name: demo, namespace: a}")
        partial = "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata: {name: app%s}\nspec: {interval: 1m}"
        for app, other in ((bare, partial % ", namespace: a"), (release(), partial % "")):
            run = self.render({"apps/repo.yaml": REPO, "apps/r.yaml": app, "apps/o.yaml": other})
            self.assertEqual((run.returncode, self.seen(), self.helm_calls()), (0, [], []), run.stderr)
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

    def test_a_helm_failure_fails_and_prints_no_value(self):
        run = self.render({"apps/repo.yaml": REPO, "apps/r.yaml": release(chart="broken", spec="values: {password: hunter2}")})
        self.assertEqual(run.returncode, 1)
        self.assertIn("apps/r.yaml", run.stderr)
        self.assertNotIn("hunter2", run.stdout + run.stderr)

    def test_invalid_yaml_fails_and_prints_no_value(self):
        for body in ("a: [hunter2", "a: !!int hunter2"):
            run = self.render({"apps/r.yaml": body})
            self.assertEqual(run.returncode, 1)
            self.assertNotIn("hunter2", run.stdout + run.stderr)
            self.assertNotIn("Traceback", run.stderr)


if __name__ == "__main__":
    unittest.main()
