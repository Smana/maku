#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Tests for render.py, offline: no GitHub, no registry, no helm."""
import contextlib
import io
import pathlib
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
import render  # noqa: E402


def release(**spec):
    return {"kind": "HelmRelease", "apiVersion": "helm.toolkit.fluxcd.io/v2", "metadata": {"name": "r", "namespace": "a"}, "spec": spec}


def chart(kind="HelmRepository", version="1.2.3"):
    return release(chart={"spec": {"chart": "c", "version": version, "sourceRef": {"kind": kind, "name": "repo"}}})


def repo(url, kind="HelmRepository", **spec):
    return {"kind": kind, "metadata": {"name": "repo", "namespace": "flux-system"}, "spec": {"url": url, **spec}}


class Test(unittest.TestCase):
    def test_where_a_chart_comes_from(self):
        https, oci = {"HelmRepository": [repo("https://x")]}, {"HelmRepository": [repo("oci://x/y/")]}
        ref = {"OCIRepository": [repo("oci://x/c", "OCIRepository", ref={"tag": "1.0.0"})]}
        self.assertEqual(render.chart_of(chart(), https), ("https://x", "c", "1.2.3"))
        self.assertEqual(render.chart_of(chart(), oci), ("oci://x/y/c", None, "1.2.3"))
        self.assertEqual(render.chart_of(release(chartRef={"kind": "OCIRepository", "name": "repo"}), ref), ("oci://x/c", None, "1.0.0"))

    def test_why_a_chart_cannot_be_rendered(self):
        for doc, flux, why in ((chart(), {}, "not in the repository"), (chart("GitRepository"), {}, "Git source"),
                               (release(values={}), {}, "overlay")):
            with self.assertRaisesRegex(render.NotRendered, why):
                render.chart_of(doc, flux)
        with tempfile.TemporaryDirectory() as tmp, self.assertRaisesRegex(render.NotRendered, "not exact"):
            render.Helm(pathlib.Path(tmp)).pull("https://x", "c", "1.x")

    def test_a_source_that_moves_touches_its_releases(self):
        flux = {"HelmRelease": [release(chartRef={"kind": "OCIRepository", "name": "repo"}), chart()]}
        self.assertEqual([render.meta(r) for r in render.touched([repo("oci://x", "OCIRepository")], flux)], [("a", "r")])
        self.assertEqual(render.touched([{"kind": "Deployment", "metadata": {"name": "d"}}], flux), [])

    def test_helm_uses_no_login_and_its_error_is_not_repeated(self):
        with tempfile.TemporaryDirectory() as tmp:
            helm = render.Helm(pathlib.Path(tmp))
            self.assertTrue(all(helm.env[k].startswith(tmp) for k in ("HELM_CONFIG_HOME", "DOCKER_CONFIG")))
            for stderr, why in (("401 Unauthorized hunter2", "needs a login"), ("404 hunter2", "no longer exists"), ("hunter2", "helm template failed")):
                with mock.patch.object(render, "run", side_effect=subprocess.CalledProcessError(1, "helm", stderr=stderr)), \
                        self.assertRaisesRegex(render.NotRendered, why) as caught:
                    helm.call("template")
                self.assertNotIn("hunter2", str(caught.exception))

    def test_a_private_repository_is_refused(self):
        with tempfile.TemporaryDirectory() as tmp, mock.patch.object(render, "run", return_value='{"visibility": "PRIVATE"}') as run, \
                mock.patch.object(sys, "argv", ["render.py", "o/r", "--work", tmp + "/w"]), contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(render.main(), 1)
            self.assertEqual(run.call_count, 1)
            self.assertFalse(pathlib.Path(tmp, "w").exists())

    def test_the_renderer_is_this_one_not_the_examples(self):
        self.assertEqual(pathlib.Path(render.__file__).parent, pathlib.Path(__file__).resolve().parent)

    def test_two_releases_of_one_name_are_both_rendered(self):
        flux = {"HelmRelease": [chart(version="1.0.0"), chart(version="2.0.0")]}
        self.assertEqual(len(render.touched([repo("https://x")], flux)), 2)

    def test_a_source_the_repository_does_not_settle_is_not_guessed(self):
        for sources, why in (([repo("https://x"), repo("https://y")], "different sources"),
                             ([{**repo("https://x"), "sops": {}}], "encrypted"),
                             ([repo("/etc")], "not an address")):
            with self.assertRaisesRegex(render.NotRendered, why):
                render.chart_of(chart(), {"HelmRepository": sources})
        pinned = repo("oci://x/c", "OCIRepository", ref={"tag": "1.0.0", "digest": "sha256:a"})
        ref = release(chartRef={"kind": "OCIRepository", "name": "repo"})
        with self.assertRaisesRegex(render.NotRendered, "digest"):
            render.chart_of(ref, {"OCIRepository": [pinned]})
        exact = repo("oci://x/c", "OCIRepository", ref={"semver": "1.0.0"})
        self.assertEqual(render.chart_of(ref, {"OCIRepository": [exact]}), ("oci://x/c", None, "1.0.0"))

    def test_a_name_that_reads_as_a_flag_is_not_given_to_helm(self):
        with tempfile.TemporaryDirectory() as tmp, mock.patch.object(render, "run") as run:
            bad = release(releaseName="--post-renderer=/bin/sh")
            with self.assertRaisesRegex(render.NotRendered, "no plain name"):
                render.Helm(pathlib.Path(tmp)).template(bad, {})
            run.assert_not_called()

    def test_what_the_render_does_not_fully_know(self):
        plain = chart()
        overlay = {**release(values={}), "metadata": {"name": "r"}}
        kustomization = lambda **k: ("apps/kustomization.yaml", {"apiVersion": "kustomize.config.k8s.io/v1beta1", "kind": "Kustomization", **k})
        flux_layer = lambda **k: ("c/f.yaml", {"apiVersion": "kustomize.toolkit.fluxcd.io/v1", "kind": "Kustomization", "spec": k})
        aimed = lambda **target: [{"target": target, "patch": "[]"}]
        cases = (
            (plain, [], [], None),
            (release(valuesFrom=[{"kind": "Secret"}]), [], [], "ConfigMap or a Secret"),
            (release(postRenderers=[{}]), [], [], "post renderers"),
            (release(chart={"spec": {"valuesFiles": ["a.yaml"]}}), [], [], "values file"),
            (release(values={"a": "${b}"}), [], [], "variable"),
            (plain, [("o.yaml", overlay)], [], "another document"),
            (plain, [kustomization(patches=aimed(kind="HelmRelease", name="r"))], [], "patch"),
            (plain, [kustomization(patches=aimed(kind="Helm.*"))], [], "patch"),
            (plain, [flux_layer(patches=aimed(kind="HelmRepository"))], [], "patch"),
            (plain, [kustomization(patches=[{"patch": "kind: HelmRelease\nmetadata: {name: r}\n"}])], [], "patch"),
            (plain, [kustomization(patches=[{"path": "missing.yaml"}])], [], "patch"),
            (plain, [kustomization(patches=aimed(kind="HelmRelease", name="other"))], [], None),
            (plain, [kustomization(patches=aimed(kind="Deployment"))], [], None),
            (plain, [kustomization(patches=[{"patch": "kind: Deployment\nmetadata: {name: r}\n"}])], [], None),
            (plain, [kustomization(images=[{"name": "n"}])], [], "rewrites"),
            (plain, [], ["kind: HelmRelease\nname: r\nname: r\n"], "cannot be read"),
        )
        for doc, others, unreadable, why in cases:
            objects = [("r.yaml", doc), *others]
            got = render.doubts(pathlib.Path("/nowhere"), [doc], objects, unreadable, render.flux_objects(objects))
            with self.subTest(doc=doc, others=others):
                self.assertEqual(bool(got), why is not None, got)
                self.assertIn(why or "", " ".join(got))

    def test_a_blanked_value_that_differs_is_seen(self):
        hook = "apiVersion: admissionregistration.k8s.io/v1\nkind: ValidatingWebhookConfiguration\nmetadata: {name: h}\nwebhooks: [{clientConfig: {caBundle: %s}}]\n"
        summed = "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: d, annotations: {checksum/c: %s}}\n"
        for doc, where, hidden in ((hook, "a.yaml", True), (hook, "_helm/0.yaml", True), (summed, "a.yaml", True), (summed, "_helm/0.yaml", False)):
            with self.subTest(where=where, doc=doc), tempfile.TemporaryDirectory() as tmp:
                sides = [pathlib.Path(tmp, side) for side in ("base", "head")]
                for side, value in zip(sides, ("one", "two")):
                    (side / "_helm").mkdir(parents=True)
                    (side / where).write_text(doc % value)
                self.assertEqual(render.blanked(*sides), hidden)
                self.assertFalse(render.blanked(sides[0], sides[0]))

    def test_one_update_end_to_end_without_helm(self):
        """A source's tag moves: its release is rendered on both sides, so the move is not unseen."""
        source = "apiVersion: source.toolkit.fluxcd.io/v1\nkind: OCIRepository\nmetadata: {name: repo, namespace: a}\nspec: {url: \"oci://x/c\", ref: {tag: %s}}\n"
        ref = "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata: {name: r, namespace: a}\nspec: {chartRef: {kind: OCIRepository, name: repo}}\n"

        class Fake:
            def template(self, release, flux, again=False):
                return "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\ndata: {k: v}\n"

            def generates(self, *_):
                return False

        with tempfile.TemporaryDirectory() as tmp:
            tmp = pathlib.Path(tmp)
            clone = tmp / "clone"
            clone.mkdir()
            git = lambda *a: render.run("git", "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", *a, cwd=clone).strip()
            git("init", "-q")
            commits = []
            for tag, extra in (("1.0.0", "a"), ("1.0.1", "b")):
                (clone / "source.yaml").write_text(source % tag)
                (clone / "release.yaml").write_text(ref)
                (clone / "tool.sh").write_text(extra)
                git("add", "-A")
                git("commit", "-qm", tag)
                commits.append(git("rev-parse", "HEAD"))
            names = render.differing(clone, *commits)
            node = {"number": 1, "title": "t", "changedFiles": 2, "author": {"login": "renovate"}, "mergedBy": {"login": "renovate"}}
            entry = render.update(clone, tmp, Fake(), node, names, render.manifests(clone, *commits, names), *commits)
            self.assertEqual((entry.get("notRendered"), entry.get("doubts"), entry["alone"]), (None, [], True))
            proof = render.json.loads((tmp / "updates/1/proof.json").read_text())
            self.assertEqual([c["field"] for c in proof["changes"]], ["spec.ref.tag"])
            self.assertEqual(proof["unseen"], ["file/File/-/tool.sh"])
            short = render.update(clone, tmp, Fake(), {**node, "changedFiles": 3}, names, ["source.yaml"], *commits)
            self.assertIn("does not hold all", short["notRendered"])


if __name__ == "__main__":
    unittest.main()
