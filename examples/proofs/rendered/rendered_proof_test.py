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
apiVersion: v1
kind: Webhook
metadata: {name: hook-2026-12-23-10-20-%s}
clientConfig: {caBundle: "%s"}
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


if __name__ == "__main__":
    unittest.main()
