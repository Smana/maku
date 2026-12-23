#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Tests of rendered_proof.py: python3 rendered_proof_test.py"""
import contextlib
import io
import json
import pathlib
import tempfile
import traceback
import unittest
from unittest import mock

import rendered_proof

BASE, HEAD = "b" * 40, "a" * 40

DEPLOYMENT = """
apiVersion: apps/v1
kind: Deployment
metadata: {name: cnpg, namespace: cnpg-system, labels: {app.kubernetes.io/version: "%(v)s", team: a}}
spec:
  selector: {matchLabels: {app: cnpg}}
  template:
    metadata: {annotations: {checksum/config: "%(sum)s"}}
    spec: {containers: [{name: manager, image: "ghcr.io/a/b:%(v)s", args: [%(args)s]}]}
"""
ROLE = """
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata: {name: cloudnative-pg}
rules: [{apiGroups: [""], resources: [pods], verbs: [%s]}]
"""
SECRET = """
apiVersion: v1
kind: Secret
metadata: {name: s, namespace: a, labels: {version: "%s"}}
stringData: {password: %s, image: "%s"}
"""
HOOK = """
apiVersion: admissionregistration.k8s.io/v1
kind: ValidatingWebhookConfiguration
metadata: {name: hook-2026-12-23-10-20-%s}
webhooks: [{name: a, clientConfig: {caBundle: "%s"}}]
"""
RELEASE = """
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: cnpg, namespace: cnpg-system}
spec: {chart: {spec: {chart: cnpg, version: %s}}}
"""
OCI = """
apiVersion: source.toolkit.fluxcd.io/v1
kind: OCIRepository
metadata: {name: chart, namespace: cnpg-system}
spec: {url: "oci://x/y", ref: {tag: "%s"}}
---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: cnpg, namespace: cnpg-system}
spec: {chartRef: {kind: OCIRepository, name: chart}}
"""
CONFIG = """
apiVersion: v1
kind: ConfigMap
metadata: {name: c, namespace: a}
data: {k: "%s"}
"""
GIT = """
apiVersion: source.toolkit.fluxcd.io/v1
kind: GitRepository
metadata: {name: gateway-api, namespace: flux-system}
spec: {url: "https://x/y", ref: {tag: %s}}
"""


def deployment(v="1.30.1", total="x", args="a"):
    return DEPLOYMENT % {"v": v, "sum": total, "args": args}


class RenderedProof(unittest.TestCase):
    def run_on(self, base, head, seen=("", "")):
        with tempfile.TemporaryDirectory() as tmp:
            sides = []
            for name, body, lines in (("base", base, seen[0]), ("head", head, seen[1])):
                side = pathlib.Path(tmp) / name
                side.mkdir()
                (side / "all.yaml").write_text(body, encoding="utf-8")
                (side / "rendered.txt").write_text(lines, encoding="utf-8")
                sides.append(str(side))
            out = pathlib.Path(tmp) / "proof.json"
            log = io.StringIO()
            with contextlib.redirect_stdout(log), contextlib.redirect_stderr(log):
                code = rendered_proof.main([*sides, "--base", BASE, "--head", HEAD, "--out", str(out)])
            self.log = log.getvalue()
            return code, json.loads(out.read_text(encoding="utf-8")) if out.exists() else None

    def fields(self, base, head, seen=("", "")):
        code, report = self.run_on(base, head, seen)
        self.assertEqual(code, 0)
        return [(c["object"].split("/")[-3], c["op"], c.get("field"), c.get("from"), c.get("to")) for c in report["changes"]]

    def test_versions_carry_their_values(self):
        self.assertEqual(self.fields(deployment(), deployment("1.30.2")), [
            ("Deployment", "changed", "metadata.labels[app.kubernetes.io/version]", "1.30.1", "1.30.2"),
            ("Deployment", "changed", "spec.template.spec.containers[].image", "ghcr.io/a/b:1.30.1", "ghcr.io/a/b:1.30.2")])

    def test_any_other_change_is_a_path_alone(self):
        self.assertEqual(self.fields(deployment() + "---" + ROLE % "get", deployment(args="b") + "---" + ROLE % "get, delete"), [
            ("Deployment", "changed", "spec.template.spec.containers[].args[]", None, None),
            ("ClusterRole", "changed", "rules[].verbs[]", None, None)])

    def test_objects_come_and_go(self):
        self.assertEqual(self.fields(deployment(), deployment() + "---" + ROLE % "get"), [("ClusterRole", "added", None, None, None)])
        self.assertEqual(self.fields(deployment() + "---" + ROLE % "get", deployment()), [("ClusterRole", "removed", None, None, None)])

    def test_per_render_values_are_blanked(self):
        self.assertEqual(self.fields(deployment() + "---" + HOOK % ("30", "AAA"), deployment(total="y") + "---" + HOOK % ("31", "BBB")), [])

    def test_no_secret_value_leaves(self):
        code, report = self.run_on(SECRET % ("1", "hunter2", "r/a:1"), SECRET % ("2", "hunter3", "r/a:2"))
        self.assertEqual(code, 0)
        self.assertEqual(sorted(c["field"] for c in report["changes"]), ["metadata.labels[version]", "stringData[image]", "stringData[password]"])
        self.assertNotRegex(json.dumps(report) + self.log, r"hunter|r/a:")
        self.assertEqual([c["field"] for c in report["changes"] if "from" in c or "to" in c], ["metadata.labels[version]"])

    def test_a_plain_equals_sign_is_text(self):  # Prometheus' CRDs list "=" among an enum's values
        role = ROLE % "get" + "---\n{apiVersion: v1, kind: Enum, metadata: {name: e}, enum: [=, '!=']}\n"
        self.assertEqual(self.fields(role, role), [])

    def test_a_chart_is_seen_only_when_both_sides_rendered_it(self):
        for seen, want in ((("cnpg-system/cnpg", "cnpg-system/cnpg"), []), (("cnpg-system/cnpg", ""), ["helm.toolkit.fluxcd.io/v2/HelmRelease/cnpg-system/cnpg"])):
            self.assertEqual(self.run_on(RELEASE % "1.0.0", RELEASE % "1.0.1", seen)[1]["unseen"], want)
        for seen, want in ((("cnpg-system/cnpg", "cnpg-system/cnpg"), []), (("", ""), ["source.toolkit.fluxcd.io/v1/OCIRepository/cnpg-system/chart"])):
            self.assertEqual(self.run_on(OCI % "1.0.0", OCI % "1.0.1", seen)[1]["unseen"], want)

    def test_a_release_without_a_namespace_is_named_with_a_dash(self):
        release = RELEASE.replace(", namespace: cnpg-system", "")
        self.assertEqual(self.run_on(release % "1.0.0", release % "1.0.1", ("-/cnpg", "-/cnpg"))[1]["unseen"], [])

    def test_a_git_source_is_never_seen(self):
        report = self.run_on(GIT % "v1.0.0", GIT % "v1.0.1")[1]
        self.assertEqual(report["unseen"], ["source.toolkit.fluxcd.io/v1/GitRepository/flux-system/gateway-api"])

    def test_a_side_that_did_not_render_fails(self):
        self.assertEqual(self.run_on(deployment(), "")[0], 1)
        code, report = self.run_on(deployment(), "a: [hunter2")
        self.assertEqual((code, report), (1, None))
        self.assertNotIn("hunter2", self.log)
        for tag in ("int", "float", "bool"):  # not a YAMLError, and its message quotes the value
            self.assertEqual(self.run_on(deployment(), f"kind: Secret\ndata: {{p: !!{tag} hunter2}}"), (1, None))
            self.assertNotIn("hunter2", self.log)

    def test_an_importer_sees_no_text_in_the_error(self):
        for body in ("a: [hunter2", "a: !!int hunter2"):
            with tempfile.TemporaryDirectory() as tmp:
                (pathlib.Path(tmp) / "all.yaml").write_text(body, encoding="utf-8")
                with self.assertRaises(rendered_proof.Unproven) as raised:
                    rendered_proof.load(tmp)
                self.assertNotIn("hunter2", "".join(traceback.format_exception(raised.exception)))

    def test_too_much_is_truncated_never_cut_silently(self):
        many = "---".join(ROLE.replace("cloudnative-pg", f"r{i}") % "get" for i in range(rendered_proof.MAX_CHANGES + 1))
        report = self.run_on(deployment(), deployment() + "---" + many)[1]
        self.assertTrue(report["truncated"])
        self.assertEqual(report["changes"], [])

    def sides(self, base, head, changed=()):
        """The report of two sides given as {path: text}; a path ending in "@" is a symlink."""
        with tempfile.TemporaryDirectory() as tmp:
            for name, files in (("base", base), ("head", head)):
                for path, body in {"keep.yaml": CONFIG % "k", **files}.items():
                    file = pathlib.Path(tmp) / name / path.rstrip("@")
                    file.parent.mkdir(parents=True, exist_ok=True)
                    if path.endswith("@"):
                        file.symlink_to(body)
                    else:
                        file.write_text(body, encoding="utf-8")
            return rendered_proof.proof(f"{tmp}/base", f"{tmp}/head", BASE, HEAD, changed=changed)

    def differ(self, base, head):
        return [(c["object"], c["op"], c.get("field")) for c in self.sides({"o.yaml": base}, {"o.yaml": head})["changes"]]

    def test_a_file_without_a_kind_is_compared_whole(self):
        for path, before, after in (("apps/values.yaml", "tag: hunter1", "tag: hunter2"),
                                    ("apps/patch.yaml", "- {op: add, value: hunter1}", "- {op: add, value: hunter2}"),
                                    ("apps/rbac.json", '{"kind": "ClusterRole", "v": "hunter1"}', '{"kind": "ClusterRole", "v": "hunter2"}'),
                                    ("apps/env", "A=hunter1", "A=hunter2"),
                                    ("HelmRelease/x/y.yaml", "a: hunter1", "a: hunter2")):
            report = self.sides({path: before}, {path: after})
            self.assertEqual(report["changes"], [{"object": "file/File/-/" + path.replace("/", "%2F"), "op": "changed", "field": "content"}])
            self.assertEqual(self.sides({path: before}, {path: before})["changes"], [])
            self.assertEqual([c["op"] for c in self.sides({}, {path: after})["changes"]], ["added"])

    def test_a_document_without_a_kind_beside_one_with(self):
        self.assertEqual([c[1:] for c in self.differ(CONFIG % 1 + "---\na: 1", CONFIG % 1 + "---\na: 2")], [("changed", "content")])

    def test_a_symlink_is_its_target(self):
        report = self.sides({"l.yaml@": "../one"}, {"l.yaml@": "../two"})
        self.assertEqual([(c["object"], c["op"]) for c in report["changes"]], [("file/File/-/l.yaml", "changed")])

    def test_a_changed_file_that_was_not_copied_is_unseen(self):
        files = {"apps/a.yaml": CONFIG % 1, "apps/l.symlink": "x", "apps/sub/inner": "x", "rendered.txt": ""}
        report = self.sides(files, files, changed=["apps/a.yaml", "apps/l", "apps/sub", "rendered.txt", "docs/ClusterRole/a b.md"])
        self.assertEqual(report["unseen"], ["file/File/-/apps%2Fsub", "file/File/-/rendered.txt", "file/File/-/docs%2FClusterRole%2Fa b.md"])

    def test_names_that_are_not_utf8_stay_apart(self):
        self.assertNotEqual(rendered_proof.file_id("a/\udcff"), rendered_proof.file_id("a/\\udcff"))

    def test_an_object_cannot_pass_for_a_file(self):
        self.assertEqual(self.run_on(deployment(), "apiVersion: file\nkind: File\nmetadata: {namespace: '-', name: x}")[0], 1)

    def test_an_object_without_a_name_takes_its_files(self):
        doc = "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: [%s]"
        report = self.sides({"apps/kustomization.yaml": doc % "a"}, {"apps/kustomization.yaml": doc % "b"})
        self.assertEqual(report["changes"][0]["object"], "kustomize.config.k8s.io/v1beta1/Kustomization/-/apps%2Fkustomization.yaml")

    def test_unseen_stays_under_what_maku_reads(self):
        report = self.sides({}, {}, changed=[f"docs/{i}" for i in range(300)])
        self.assertEqual((len(report["unseen"]), report["unseen"][-1], report["truncated"]), (200, "and 101 more", False))
        self.assertEqual(len(self.sides({}, {}, changed=[f"docs/{i}" for i in range(200)])["unseen"]), 200)

    def test_a_duplicate_key_is_unproven(self):
        for body in ("kind: Secret\nhunter2: 1\nhunter2: 2", "a: {1: x, '1': hunter2}", "a: {yes: x, true: hunter2}",
                     "a: &m {k: 1, k: 2}\nb: {<<: *m}"):
            self.assertEqual(self.run_on(deployment(), body), (1, None), body)
            self.assertIn("all.yaml: DuplicateKey", self.log)
            self.assertNotIn("hunter2", self.log)

    def test_a_key_may_override_a_merged_one(self):
        doc = "apiVersion: v1\nkind: X\nmetadata: {name: x}\na: &m {k: 1}\nb: &n {<<: *m, k: %s}\nc: {<<: *n}"
        self.assertEqual(len(self.differ(doc % 2, doc % 3)), 2)

    def carried(self, head, field_text):
        """The paths of a change that carry their values."""
        doc = head + "\nmetadata: {name: x}\n" + field_text
        report = self.sides({"o.yaml": doc.replace("@", "1")}, {"o.yaml": doc.replace("@", "2")})
        return [(c["field"], "from" in c) for c in report["changes"]]

    def test_a_pod_templates_bare_labels_may_be_selected(self):
        for prefix, body in (("spec.template.", "spec: {template: {metadata: {labels: {%s: '@'}}}}"),
                             ("spec.jobTemplate.", "spec: {jobTemplate: {metadata: {labels: {%s: '@'}}}}"),
                             ("spec.jobTemplate.spec.template.", "spec: {jobTemplate: {spec: {template: {metadata: {labels: {%s: '@'}}}}}}")):
            for label, allowed in (("version", False), ("chart", False), ("app.kubernetes.io/version", True), ("helm.sh/chart", True)):
                self.assertEqual(self.carried("apiVersion: apps/v1\nkind: X", body % label),
                                 [(f"{prefix}metadata.labels[{label}]", allowed)])
        for label in ("version", "chart"):
            self.assertEqual(self.run_on(*(f"apiVersion: v1\nkind: X\nmetadata: {{name: x, labels: {{{label}: '{v}'}}}}" for v in "12"))[1]
                             ["changes"][0]["from"], "1")

    def test_a_source_is_known_by_its_api_group(self):
        for api, kind, body, allowed in (
                ("helm.toolkit.fluxcd.io/v2", "HelmRelease", "spec: {chart: {spec: {version: '@'}}}", True),
                ("x.io/v1", "HelmRelease", "spec: {chart: {spec: {version: '@'}}}", False),
                ("source.toolkit.fluxcd.io/v1", "OCIRepository", "spec: {ref: {tag: '@'}}", True),
                ("x.io/v1", "OCIRepository", "spec: {ref: {tag: '@'}}", False)):
            self.assertEqual([c for _, c in self.carried(f"apiVersion: {api}\nkind: {kind}", body)], [allowed], (api, kind))

    def test_the_command_reads_the_changed_files(self):
        with tempfile.TemporaryDirectory() as tmp:
            for name in ("base", "head"):
                (pathlib.Path(tmp) / name).mkdir()
                (pathlib.Path(tmp) / name / "a.yaml").write_text(CONFIG % 1, encoding="utf-8")
            (pathlib.Path(tmp) / "changed").write_bytes(b"a.yaml\0x/\xff\0")
            with contextlib.redirect_stdout(io.StringIO()):
                rendered_proof.main([f"{tmp}/base", f"{tmp}/head", "--base", BASE, "--head", HEAD,
                                     "--changed", f"{tmp}/changed", "--out", f"{tmp}/p.json"])
            self.assertEqual(json.loads((pathlib.Path(tmp) / "p.json").read_text())["unseen"], ["file/File/-/x%2F\\udcff"])

    def test_a_ca_bundle_is_blanked_only_at_its_real_paths(self):
        for head, body in (("apiVersion: v1\nkind: ConfigMap", "data: {caBundle: %s}"),
                           ("apiVersion: v1\nkind: Secret", "stringData: {caBundle: %s}"),
                           ("apiVersion: cert-manager.io/v1\nkind: ClusterIssuer", "spec: {vault: {caBundle: %s}}"),
                           ("apiVersion: x.io/v1\nkind: APIService", "spec: {caBundle: %s}"),
                           ("apiVersion: admissionregistration.k8s.io/v1\nkind: ValidatingWebhookConfiguration", "caBundle: %s")):
            doc = head + "\nmetadata: {name: x}\n" + body
            self.assertEqual(len(self.differ(doc % "AAA", doc % "BBB")), 1, doc)
        for head, body in (("apiVersion: admissionregistration.k8s.io/v1\nkind: MutatingWebhookConfiguration", "webhooks: [{clientConfig: {caBundle: %s}}]"),
                           ("apiVersion: apiregistration.k8s.io/v1\nkind: APIService", "spec: {caBundle: %s}"),
                           ("apiVersion: apiextensions.k8s.io/v1\nkind: CustomResourceDefinition", "spec: {conversion: {webhook: {clientConfig: {caBundle: %s}}}}")):
            doc = head + "\nmetadata: {name: x}\n" + body
            self.assertEqual(self.differ(doc % "AAA", doc % "BBB"), [], doc)

    def test_a_timestamp_is_blanked_only_in_the_name(self):
        for kind, body in (("Secret", "stringData: {p: '%s'}"), ("ConfigMap", "data: {p: '%s'}"),
                           ("ConfigMap", "binaryData: {p: '%s'}"), ("Pod", "spec: {containers: [{args: ['--until=%s']}]}"),
                           ("Pod", "spec: {containers: [{image: 'r/a:%s'}]}")):
            doc = "apiVersion: v1\nkind: " + kind + "\nmetadata: {name: x}\n" + body
            self.assertEqual(len(self.differ(doc % "2026-01-02-03-04-05", doc % "2030-01-02-03-04-05")), 1, doc)

    def test_a_checksum_is_blanked_only_in_metadata_annotations(self):
        doc = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: x}\ndata: {annotations: {checksum/a: %s}}"
        self.assertEqual(len(self.differ(doc % "a", doc % "b")), 1)

    def test_what_yaml_tells_apart_is_a_change(self):
        doc = "apiVersion: v1\nkind: X\nmetadata: {name: x}\nspec: %s"
        for before, after in (("{a: 1}", "{a: 1, b: null}"), ("{a: 2026-12-23}", "{a: '2026-12-23'}"),
                              ("{1: a}", "{'1': a}"), ("{true: a}", "{1: a}"), ("{a: 1}", "{a: '1'}")):
            self.assertTrue(self.differ(doc % before, doc % after), (before, after))

    def test_duplicates_are_paired_in_load_order(self):
        self.assertEqual(len(self.differ(CONFIG % 1 + "---" + CONFIG % 2, CONFIG % 2 + "---" + CONFIG % 1)), 1)  # one path, once

    def test_an_object_that_moves_to_another_file_is_removed_and_added(self):
        role, other = ROLE % '"*"', CONFIG % 1
        for why, (old, new) in {
                "a gate from .Release.IsInstall to .Release.IsUpgrade": ("app.helm-install.yaml", "app.helm-upgrade.yaml"),
                "from one cluster to another": ("aws-0/app.yaml", "gcp-0/app.yaml"),
                "one release loses it, another of the chart gains it": ("app.yaml.helm-1.yaml", "other.yaml.helm-1.yaml")}.items():
            with self.subTest(why):
                report = self.sides({old: role + "---" + other, new: other}, {old: other, new: role + "---" + other})
                self.assertEqual(report["changes"], [
                    {"object": "rbac.authorization.k8s.io/v1/ClusterRole/-/cloudnative-pg", "op": op} for op in ("removed", "added")])
        # Two copies on each side, and one of them moves.
        report = self.sides({"a.yaml": role, "b.yaml": role}, {"a.yaml": role, "c.yaml": role})
        self.assertEqual([c["op"] for c in report["changes"]], ["removed", "added"])

    def test_a_list_inside_a_list_is_unwrapped(self):
        doc = "kind: List\nitems:\n- kind: List\n  items:\n  - {apiVersion: v1, kind: Secret, metadata: {name: s}, stringData: {image: %s}}"
        self.assertEqual(self.differ(doc % "hunter1", doc % "hunter2"), [("v1/Secret/-/s", "changed", "stringData[image]")])

    def test_a_list_without_items_is_compared_whole(self):
        self.assertEqual([c[1:] for c in self.differ("apiVersion: v1\nkind: List\nx: 1", "apiVersion: v1\nkind: List\nx: 2")],
                         [("changed", "content")])

    def test_no_value_of_a_secret_list_leaves(self):
        doc = "kind: SecretList\nmetadata: {name: l}\nitems: [{stringData: {a: {image: %s}}}]"
        report = self.sides({"o.yaml": doc % "hunter1"}, {"o.yaml": doc % "hunter2"})
        self.assertNotIn("hunter", json.dumps(report))

    def test_a_slash_in_a_name_does_not_move_the_kind(self):
        doc = "apiVersion: v1\nkind: ClusterRole\nmetadata: {name: a/HelmRelease/b}\nv: %s"
        self.assertEqual(self.differ(doc % 1, doc % 2)[0][0], "v1/ClusterRole/-/a%2FHelmRelease%2Fb")

    def test_a_release_that_was_not_rendered_and_changes_is_unseen(self):
        doc = RELEASE.replace("version: %s}}}", "version: 1}}, values: {image: 'r/a:%s'}}")
        self.assertEqual(self.run_on(doc % 1, doc % 2)[1]["unseen"], ["helm.toolkit.fluxcd.io/v2/HelmRelease/cnpg-system/cnpg"])
        self.assertEqual(self.run_on(doc % 1, doc % 2, ("cnpg-system/cnpg", "cnpg-system/cnpg"))[1]["unseen"], [])

    def test_the_limit_is_on_the_text_that_is_written(self):
        sides = ({"o.yaml": CONFIG % 1}, {"o.yaml": CONFIG % 2})
        with mock.patch.object(rendered_proof, "MAX_BYTES", len(json.dumps(self.sides(*sides))) + 1):
            self.assertTrue(self.sides(*sides)["truncated"])

    def test_a_file_name_cannot_forge_a_line_of_the_log(self):
        with tempfile.TemporaryDirectory() as tmp:
            (pathlib.Path(tmp) / "a\n::error::x ##[error]y.yaml").write_text("a: [", encoding="utf-8")
            log = io.StringIO()
            with contextlib.redirect_stderr(log):
                self.assertEqual(rendered_proof.main([tmp, tmp, "--base", BASE, "--head", HEAD]), 1)
        self.assertEqual(len(log.getvalue().splitlines()), 1)
        self.assertNotIn("::", log.getvalue())
        self.assertNotIn("##[", log.getvalue())

    def test_malformed_input_is_unproven_without_a_value(self):
        for body in ("kind: Secret\nmetadata: hunter2", "kind: Secret\nmetadata: {name: {hunter2: 1}}",
                     "kind: [hunter2]", "kind: Secret\ndata: &a {p: *a, q: hunter2}", "a: &a [*a, hunter2]"):
            self.assertEqual(self.run_on(deployment(), body), (1, None), body)
            self.assertNotIn("hunter2", self.log)
            self.assertNotIn("Traceback", self.log)


if __name__ == "__main__":
    unittest.main()
