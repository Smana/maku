#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Tests for render.py, offline: no GitHub, no registry, no helm."""
import contextlib
import hashlib
import io
import pathlib
import subprocess
import sys
import tarfile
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


BOT, PERSON = {"__typename": "Bot", "login": "renovate"}, {"__typename": "User", "login": "ann"}


def page(*nodes, more=False):
    return {"pageInfo": {"hasNextPage": more}, "nodes": list(nodes)}


def commit(author="renovate[bot]", committer=None, email="noreply@github.com"):
    who = lambda login: {"email": email, "user": {"login": login} if login else None}
    return {"commit": {"authors": page(who(author)), "committer": who(committer)}}


def pull(**over):
    """A pull request the bot opened and merged alone, as the query reads it."""
    return {"number": 1, "title": "t", "changedFiles": 2, "author": BOT, "mergedBy": BOT, "autoMergeRequest": None,
            "reviews": page(), "commits": page(commit()), "timelineItems": page(), "files": page({"path": "source.yaml"}), **over}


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

    def test_the_kubernetes_version_helm_renders_for_is_read_from_helm(self):
        with tempfile.TemporaryDirectory() as tmp:
            helm = render.Helm(pathlib.Path(tmp))
            out = "---\n# Source: probe/templates/v.yaml\nkubeVersion: v1.34.0\n"
            with mock.patch.object(render, "run", return_value=out):
                self.assertEqual(helm.kube_version(), "v1.34.0")
            for said in ({"return_value": "nothing"}, {"side_effect": subprocess.CalledProcessError(1, "helm", stderr="x")}, {"side_effect": OSError("x")}):
                with self.subTest(said), mock.patch.object(render, "run", **said):
                    self.assertEqual(helm.kube_version(), "")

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
            (release(upgrade={"preserveValues": True}), [], [], "keeps values"),
            (release(valuesFrom=[{"kind": "Secret"}]), [], [], "ConfigMap or a Secret"),
            (release(postRenderers=[{}]), [], [], "edits the chart's output"),
            (release(chart={"spec": {"valuesFiles": ["a.yaml"]}}), [], [], "another settings file"),
            (release(values={"a": "${b}"}), [], [], "${variable}"),
            (plain, [("o.yaml", overlay)], [], "overrides part of this release"),
            (plain, [kustomization(patches=aimed(kind="HelmRelease", name="r"))], [], "modifies what this update changes"),
            (plain, [kustomization(patches=aimed(kind="Helm.*"))], [], "modifies what this update changes"),
            (plain, [flux_layer(patches=aimed(kind="HelmRepository"))], [], "modifies what this update changes"),
            (plain, [kustomization(patches=[{"patch": "kind: HelmRelease\nmetadata: {name: r}\n"}])], [], "modifies what this update changes"),
            (plain, [kustomization(patches=[{"path": "missing.yaml"}])], [], "modifies what this update changes"),
            (plain, [kustomization(patches=aimed(kind="HelmRelease", name="other"))], [], None),
            (plain, [kustomization(patches=aimed(kind="Deployment"))], [], None),
            (plain, [kustomization(patches=[{"patch": "kind: Deployment\nmetadata: {name: r}\n"}])], [], None),
            (plain, [kustomization(images=[{"name": "n"}])], [], "which this page does not apply"),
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
            def template(self, release, flux, again=False, crds=False):
                out = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\ndata: {k: v}\n"
                if crds:
                    tag = flux["OCIRepository"][0]["spec"]["ref"]["tag"]
                    for name in ["kept"] + (["new"] if tag == "1.0.1" else []):
                        out += ("---\napiVersion: apiextensions.k8s.io/v1\nkind: CustomResourceDefinition\n"
                                f"metadata: {{name: {name}}}\nspec: {{v: '{tag}'}}\n")
                return out

            generates = render.Helm.generates

            def reads(self, *_):
                return []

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
            node = pull()
            entry = render.update(clone, tmp, Fake(), node, names, render.manifests(clone, *commits, names), *commits)
            self.assertEqual((entry.get("notRendered"), entry.get("doubts"), entry["alone"]), (None, [], True))
            proof = render.json.loads((tmp / "updates/1/proof.json").read_text())
            self.assertEqual([(c["object"].rsplit("/", 1)[-1], c.get("field")) for c in proof["changes"]], [("new", None), ("repo", "spec.ref.tag")])
            self.assertEqual(proof["unseen"], ["file/File/-/tool.sh"])
            short = render.update(clone, tmp, Fake(), {**node, "changedFiles": 3}, names, ["source.yaml"], *commits)
            self.assertIn("does not hold all", short["notRendered"])

            # Rebased as two commits: the parent is the pull request's own first commit.
            parent = lambda *numbers: {"mergeCommit": {"oid": commits[1], "parents": {"nodes": [
                {"oid": commits[0], "associatedPullRequests": page(*({"number": n} for n in numbers))}]}}}
            with contextlib.redirect_stderr(io.StringIO()):
                entries, elsewhere = render.collect([pull(**parent(1))], clone, tmp, Fake(), 50)
            self.assertIn("rebased", entries[0]["notRendered"])
            self.assertEqual(elsewhere, 0)
            # It counts only when a path of it is a manifest, as far as GitHub lists them.
            for files, counted in ((page({"path": "tool.sh"}), False), (page({"path": "tool.sh"}, more=True), True),
                                   (page({"path": "gone.yaml"}), True)):
                with contextlib.redirect_stderr(io.StringIO()):
                    entries, elsewhere = render.collect([pull(**parent(1), files=files)], clone, tmp, Fake(), 50)
                self.assertEqual((len(entries), elsewhere), (1, 0) if counted else (0, 1), files)
            many = parent(9)
            many["mergeCommit"]["parents"]["nodes"][0]["associatedPullRequests"] = page({"number": 9}, more=True)
            with contextlib.redirect_stderr(io.StringIO()):
                entries, _ = render.collect([pull(**many)], clone, tmp, Fake(), 50)
            self.assertNotIn("rebased as several", entries[0]["notRendered"])
            self.assertIn("too many pull requests", entries[0]["notRendered"])
            with contextlib.redirect_stderr(io.StringIO()):
                entries, _ = render.collect([pull(**parent(9))], clone, tmp, Fake(), 50)
            self.assertNotIn("notRendered", entries[0])

            for name in ("rendered.txt", "_helm/0.yaml"):
                taken = render.update(clone, tmp, Fake(), pull(changedFiles=1), [name], [], *commits)
                self.assertIn("this script uses", taken["notRendered"])

    def test_merged_alone_is_claimed_only_when_no_person_shows(self):
        self.assertTrue(render.alone(pull()))
        self.assertTrue(render.alone(pull(reviews=page({"state": "APPROVED", "author": BOT}, {"state": "COMMENTED", "author": PERSON}),
                                          autoMergeRequest={"enabledBy": BOT}, timelineItems=page({"actor": BOT}),
                                          commits=page(commit(committer="renovate[bot]", email="x@y")))))
        for why, over in {
            "a person merged": {"mergedBy": PERSON},
            "a person opened": {"author": PERSON, "mergedBy": PERSON},
            "a person approved": {"reviews": page({"state": "APPROVED", "author": PERSON})},
            "an approval since dismissed": {"reviews": page({"state": "DISMISSED", "author": PERSON})},
            "a reviewer who is gone": {"reviews": page({"state": "APPROVED", "author": None})},
            "a person's commit": {"commits": page(commit(), commit(author="ann", committer="ann"))},
            "a commit of nobody GitHub knows": {"commits": page(commit(author=None))},
            "a person rewrote a commit": {"commits": page(commit(committer="ann", email="ann@x"))},
            "a person switched auto-merge on": {"timelineItems": page({"actor": PERSON})},
            "a person's auto-merge request": {"autoMergeRequest": {"enabledBy": PERSON}},
            "more reviews than a page": {"reviews": page(more=True)},
            "more commits than a page": {"commits": page(commit(), more=True)},
            "more events than a page": {"timelineItems": page(more=True)},
        }.items():
            with self.subTest(why):
                self.assertFalse(render.alone(pull(**over)))

    def refused(self, *args):
        with mock.patch.object(sys, "argv", ["render.py", "o/r", *args]), mock.patch.object(render, "run") as run, \
                contextlib.redirect_stderr(io.StringIO()) as said:
            try:
                code = render.main()
            except SystemExit as err:
                code = err.code
        self.assertNotEqual(code, 0)
        run.assert_not_called()
        return said.getvalue()

    def test_an_author_that_is_not_a_bot_is_refused(self):
        with tempfile.TemporaryDirectory() as tmp:
            self.assertIn("app/", self.refused("--work", tmp + "/w", "--author", "ann"))

    def test_a_work_directory_in_this_repository_is_refused(self):
        inside = pathlib.Path(__file__).resolve().parent / "w"
        self.assertIn("outside", self.refused("--work", str(inside)))
        self.assertFalse(inside.exists())

    def test_crds_of_a_chart_are_rendered_only_when_asked(self):
        for crds in (False, True):
            with self.subTest(crds), tempfile.TemporaryDirectory() as tmp, \
                    mock.patch.object(render, "run", return_value="") as run, \
                    mock.patch.object(render.Helm, "pull", return_value="c.tgz"), \
                    mock.patch.object(render, "chart_of", return_value=()):
                render.Helm(pathlib.Path(tmp)).template(release(), {}, crds=crds)
                self.assertEqual("--include-crds" in run.call_args.args, crds)

    def test_a_charts_crds_count_as_flux_applies_them(self):
        """helm-controller on upgrade: Create by default, which leaves an existing definition alone."""
        old, new, added, gone = ({"v": v} for v in ("old", "new", "added", "gone"))
        for policy, base, head in ((None, [], [added]), ("Create", [], [added]), ("", [], [added]),
                                   ("CreateReplace", [old], [new, added]), ("Skip", [], [])):
            with self.subTest(policy):
                before = {"changed": (policy, old), "gone": (policy, gone)}
                after = {"changed": (policy, new), "added": (policy, added)}
                self.assertEqual(render.applied(before, after), (base, head))

    def rendered(self, *policies):
        """What render() finds for one release per upgrade.crds policy."""
        calls = []

        class Fake:
            def template(self, release, flux, again=False, crds=False):
                calls.append(crds)  # a name that differs at every call, as a timestamp makes it
                out = f"apiVersion: v1\nkind: ConfigMap\nmetadata: {{name: c-{len(calls)}}}\n"
                if crds:
                    out += "---\napiVersion: apiextensions.k8s.io/v1\nkind: CustomResourceDefinition\nmetadata: {name: x}\n"
                return out

            def generates(self, *_):
                return False

            def reads(self, release, flux):
                return ["read of " + release["metadata"]["name"]]

        with tempfile.TemporaryDirectory() as tmp:
            tmp = pathlib.Path(tmp)
            (tmp / "tree").mkdir()
            names = []
            for number, policy in enumerate(policies):
                doc = release(upgrade={"crds": policy} if policy else {})
                doc["metadata"]["name"] = f"r{number}"
                names.append(f"{number}.yaml")
                (tmp / "tree" / names[-1]).write_text(render.yaml.safe_dump(doc))
            return render.render(tmp / "tree", names, Fake(), tmp / "out")

    def test_only_a_definition_comes_from_a_crds_folder(self):
        self.assertEqual([doc["kind"] for _, doc in self.rendered(None)["crds"].values()], ["CustomResourceDefinition"])

    def test_the_strongest_policy_of_the_releases_that_ship_a_crd_wins(self):
        for policies, strongest in (((None, "Skip"), None), (("Skip", None), None), (("Create", "Skip"), "Create"),
                                    (("Skip", "Create"), "Create"), (("CreateReplace", "Skip"), "CreateReplace"),
                                    (("Skip", "CreateReplace"), "CreateReplace"), (("Create", "CreateReplace"), "CreateReplace"),
                                    (("CreateReplace", None), "CreateReplace"), (("Skip", "Skip"), "Skip")):
            with self.subTest(policies):
                self.assertEqual([policy for policy, _ in self.rendered(*policies)["crds"].values()], [strongest])

    def chart_reads(self, files, **spec):
        """What Helm says a chart of these files reads, and the arguments it then renders it with."""
        data = io.BytesIO()
        with tarfile.open(fileobj=data, mode="w:gz") as archive:
            for name, body in files.items():
                entry = tarfile.TarInfo(name)
                body = body.encode() if isinstance(body, str) else body
                entry.size = len(body)
                archive.addfile(entry, io.BytesIO(body))
        with tempfile.TemporaryDirectory() as tmp, mock.patch.object(render, "run", return_value="") as run:
            helm = render.Helm(pathlib.Path(tmp))
            folder = helm.charts / hashlib.sha256(b"https://x c 1.2.3").hexdigest()[:16]
            folder.mkdir(parents=True)
            (folder / "c-1.2.3.tgz").write_bytes(data.getvalue())
            doc = chart()
            doc["spec"].update(spec)
            flux = {"HelmRepository": [repo("https://x")]}
            found = helm.reads(doc, flux)
            helm.template(doc, flux)
            # The archive that is scanned is the one that is rendered, and nothing is pulled for either.
            self.assertEqual(run.call_args.args[3], str(folder / "c-1.2.3.tgz"))
            self.assertEqual(run.call_count, 1)
        return found

    def test_what_a_chart_reads_of_the_cluster_is_a_doubt(self):
        of = lambda action: {"c/templates/a.yaml": "a: {{ %s }}\n" % action}
        for why, files, said in (
                ("lookup", of('lookup "v1" "Secret" "a" "b"'), "objects already in the cluster"),
                ("revision", of(".Release.Revision"), "revision number"),
                ("the version's text", of('contains "-eks" .Capabilities.KubeVersion.Version'), "text of the Kubernetes version"),
                ("helm's version", of(".Capabilities.HelmVersion.Version"), "version of Helm"),
                ("all of it", of(".Capabilities | toYaml"), "everything about the release or the cluster"),
                ("unreadable", {"c/templates/a.yaml": "a: {{ \"x }}\n"}, "a template this script cannot read"),
                ("an API not written out", of(".Capabilities.APIVersions.Has .Values.api"), "an API it does not name"),
                ("an API", of('.Capabilities.APIVersions.Has "monitoring.coreos.com/v1"'), "the API monitoring.coreos.com/v1"),
                ("an API that would be markdown", of('.Capabilities.APIVersions.Has "[x](https://e) @all"'), "an API it does not name"),
                ("an API GitHub would link", of('.Capabilities.APIVersions.Has "www.evil.example/phish"'), "an API it does not name"),
                ("the same in capitals", of('.Capabilities.APIVersions.Has "a.WwW.example/v1"'), "an API it does not name"),
                ("the longest name said", of('.Capabilities.APIVersions.Has "%s"' % ("a" * 58)), "a" * 58),
                ("a longer one", of('.Capabilities.APIVersions.Has "%s"' % ("a" * 59)), "an API it does not name"),
                ("no archive", {"c/files/x.tgz": "not an archive"}, "an archive this script cannot read"),
        ):
            with self.subTest(why):
                found = self.chart_reads(files)
                self.assertEqual(len(found), 1, found)
                self.assertIn(said, found[0])
                self.assertTrue(found[0].startswith("a chart"), found[0])
                self.assertNotIn("www.", found[0].lower())
                self.assertNotIn("@", found[0])
                self.assertLess(len(found[0]), 120)  # a page cuts what is longer

    def test_a_subchart_and_the_values_are_read_too(self):
        inner = io.BytesIO()
        with tarfile.open(fileobj=inner, mode="w:gz") as archive:
            entry = tarfile.TarInfo("sub/templates/a.yaml")
            entry.size = len(b"{{ .Release.Revision }}")
            archive.addfile(entry, io.BytesIO(b"{{ .Release.Revision }}"))
        self.assertTrue(self.chart_reads({"c/charts/sub-1.tgz": inner.getvalue()}))
        self.assertTrue(self.chart_reads({}, values={"a": '{{ lookup "v1" "Secret" "a" "b" }}'}))

    def test_an_ordinary_chart_stays_clean(self):
        self.assertEqual(self.chart_reads({
            "c/templates/a.yaml": '{{- /* lookup */ -}}\nname: {{ .Release.Name }}\nv: {{ .Chart.Version }}\n'
                                  '{{ if semverCompare ">=1.25" .Capabilities.KubeVersion.Version }}x: 1{{ end }}\n'
                                  '{{ if .Capabilities.APIVersions.Has "policy/v1" }}y: 1{{ end }}\n',
            "c/README.md": "Run lookup, then look at the Revision.\n"}, values={"a": "b"}), [])

    def test_what_a_chart_reads_is_among_the_doubts_of_its_update(self):
        self.assertIn("read of r0", self.rendered(None)["doubts"])

    def test_a_release_that_comes_or_goes_moves_no_other_releases_objects(self):
        class Fake:
            def template(self, release, flux, again=False, crds=False):
                return ("apiVersion: rbac.authorization.k8s.io/v1\nkind: ClusterRole\n"
                        f"metadata: {{name: {release['metadata']['name']}}}\nrules: []\n")

            generates = render.Helm.generates

            def reads(self, *_):
                return []

        with tempfile.TemporaryDirectory() as tmp:
            tmp = pathlib.Path(tmp)
            for side, names in (("base", ["a", "b"]), ("head", ["b"])):
                tree = tmp / "tree" / side
                tree.mkdir(parents=True)
                (tree / "source.yaml").write_text(render.yaml.safe_dump({**repo("https://x"), "apiVersion": "source.toolkit.fluxcd.io/v1"}))
                for name in names:
                    doc = chart()
                    doc["metadata"]["name"] = name
                    (tree / f"{name}.yaml").write_text(render.yaml.safe_dump(doc))
                render.render(tree, ["source.yaml"], Fake(), tmp / side)
            changes = render.rendered_proof.proof(tmp / "base", tmp / "head", "a" * 40, "b" * 40)["changes"]
            self.assertEqual([c["object"].rsplit("/", 1)[-1] for c in changes if "/ClusterRole/" in c["object"]], ["a"])

    def namesakes(self, base, head, paths):
        """The objects that come or go when two releases share a namespace and a name. A release is
        its file's chart values: a release with a role renders a ClusterRole, any other a ConfigMap."""
        class Fake:
            def template(self, release, flux, again=False, crds=False):
                if release["spec"]["values"].get("role"):
                    return "apiVersion: rbac.authorization.k8s.io/v1\nkind: ClusterRole\nmetadata: {name: x}\nrules: []\n"
                return "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\n"

            generates = render.Helm.generates

            def reads(self, *_):
                return []

        with tempfile.TemporaryDirectory() as tmp:
            tmp = pathlib.Path(tmp)
            for side, files in (("base", base), ("head", head)):
                tree = tmp / "tree" / side
                tree.mkdir(parents=True)
                url = "https://" + side
                (tree / "source.yaml").write_text(render.yaml.safe_dump({**repo(url), "apiVersion": "source.toolkit.fluxcd.io/v1"}))
                for name, values in files.items():
                    doc = chart()
                    doc["spec"]["values"] = values
                    (tree / name).write_text(render.yaml.safe_dump(doc))
                render.render(tree, paths, Fake(), tmp / side)
            changes = render.rendered_proof.proof(tmp / "base", tmp / "head", "a" * 40, "b" * 40)["changes"]
            return [(c["op"], c["object"].split("/")[-3]) for c in changes if c["op"] != "changed"]

    def test_removing_one_of_two_namesakes_moves_nothing_of_the_other(self):
        a, b = {"n": 1}, {"role": True}
        changes = self.namesakes({"a.yaml": a, "b.yaml": b}, {"b.yaml": b}, ["a.yaml", "source.yaml"])
        self.assertEqual([c for c in changes if c[1] == "ClusterRole"], [])

    def test_a_namesake_that_reads_like_a_changed_release_is_not_dropped_from_one_side(self):
        same = {"role": True}
        changes = self.namesakes({"a.yaml": same, "b.yaml": same}, {"a.yaml": {"role": True, "n": 2}, "b.yaml": same},
                                 ["a.yaml", "source.yaml"])
        self.assertEqual(changes, [])

    def test_a_plain_manifest_an_overlay_edits_is_not_fully_known(self):
        plain = {"apiVersion": "apps/v1", "kind": "Deployment", "metadata": {"name": "d"}}
        layer = {"apiVersion": "kustomize.config.k8s.io/v1beta1", "kind": "Kustomization"}
        for over, why in (({"images": [{"name": "n"}]}, "which this page does not apply"),
                          ({"patches": [{"target": {"kind": "Deployment"}, "patch": "[]"}]}, "modifies what this update changes"),
                          ({"patches": [{"target": {"kind": "Service"}, "patch": "[]"}]}, None)):
            objects = [("k/kustomization.yaml", {**layer, **over})]
            got = render.doubts(pathlib.Path("/nowhere"), [], objects, [], render.flux_objects(objects), [plain])
            with self.subTest(over):
                self.assertEqual(bool(got), why is not None, got)
                self.assertIn(why or "", " ".join(got))


if __name__ == "__main__":
    unittest.main()
