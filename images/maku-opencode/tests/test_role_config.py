"""Role configuration and OpenCode 2.4.1 debug config validation tests (OpenCode plan Task 6)."""
import fnmatch
import json
import os
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
sys.path.insert(0, HERE)
sys.path.insert(0, os.path.join(HERE, "..", "maku-harness"))  # browser_tools, as /opt/agent holds both
import config as oc_config  # noqa: E402
import role_config  # noqa: E402

PUBLIC = {
    "ROLE": "implementer",
    "MODEL": "agent-default",
    "LLM_BASE_URL": "http://127.0.0.1:4000/v1",
    "DATA_CLASS": "public",
}

INTERNAL = {
    **PUBLIC,
    "DATA_CLASS": "internal",
    "LIGHT_BASE_URL": "http://127.0.0.1:4000/v1",
    "LIGHT_MODEL": "tier-light",
}


class RoleConfigTest(unittest.TestCase):
    def test_reviewer_cannot_edit_or_launch_subagents(self):
        c = role_config.role_config({"ROLE": "reviewer", "MODEL": "agent-default"})
        perms = c["agents"]["reviewer"]["permissions"]
        self.assertIn({"action": "edit", "resource": "*", "effect": "deny"}, perms)
        self.assertIn({"action": "subagent", "resource": "*", "effect": "deny"}, perms)
        self.assertIn({"action": "webfetch", "resource": "*", "effect": "deny"}, perms)
        self.assertIn({"action": "external_directory", "resource": "*", "effect": "deny"}, perms)
        self.assertIn({"action": "question", "resource": "*", "effect": "deny"}, perms)

    def test_every_role_denies_question_tool(self):
        expected = {"action": "question", "resource": "*", "effect": "deny"}
        for role in ("implementer", "tester", "reviewer", "triager", "search", "nonsense"):
            for always_ask in (False, True):
                perms = role_config._role_permissions(role, test_paths=["**"], always_ask=always_ask)
                self.assertIn(expected, perms, (role, always_ask))
                last = [r for r in perms if r["action"] in ("question", "*")][-1]
                self.assertEqual(last, expected, (role, always_ask))

        cfg = role_config.role_config(PUBLIC, test_paths=["**"])
        for role in ("implementer", "reviewer", "tester", "triager", "search"):
            perms = cfg["agents"][role]["permissions"]
            last = [r for r in perms if r["action"] in ("question", "*")][-1]
            self.assertEqual(last, expected, role)

    def test_tester_edits_are_limited_to_declared_test_paths(self):
        c = role_config.role_config({"ROLE": "tester", "MODEL": "agent-default"}, test_paths=["tests/**"])
        perms = c["agents"]["tester"]["permissions"]
        deny_idx = perms.index({"action": "edit", "resource": "*", "effect": "deny"})
        allow_idx = perms.index({"action": "edit", "resource": "tests/**", "effect": "allow"})
        self.assertLess(deny_idx, allow_idx)

    def test_effort_is_a_model_variant_not_a_secret(self):
        c = role_config.role_config({"MODEL": "agent-default", "LLM_REASONING_EFFORT": "medium"})
        self.assertEqual(c["model"], "maku/agent-default#medium")
        serialized = json.dumps(c)
        self.assertNotIn("injected-by-identity-proxy", serialized)
        variants = c["providers"]["maku"]["models"]["agent-default"]["variants"]
        self.assertEqual([v["id"] for v in variants], ["low", "medium", "high"])
        self.assertEqual(variants[1]["body"], {"reasoning_effort": "medium"})

    def test_aliases_come_from_the_run_controller(self):
        # Gemini plan A5: MAKU_ALIASES is the run's listener's aliases, so a new one needs no image.
        c = role_config.role_config({**PUBLIC, "MODEL": "gemini-standard", "MAKU_ALIASES": "agent-default,gemini-standard"})
        models = c["providers"]["maku"]["models"]
        self.assertEqual(list(models), ["agent-default", "gemini-standard"])
        self.assertEqual([v["id"] for v in models["gemini-standard"]["variants"]], ["low", "medium", "high"])
        self.assertEqual(c["model"], "maku/gemini-standard#high")

    def test_aliases_fall_back_to_the_defaults(self):
        c = role_config.role_config(PUBLIC)
        self.assertEqual(list(c["providers"]["maku"]["models"]), list(role_config.DEFAULT_ALIASES))

    def test_internal_cache_marker_and_public_omission(self):
        self.assertEqual(
            role_config.role_config(INTERNAL)["providers"]["maku"]["compatibility"]["cacheFormat"],
            "anthropic",
        )
        self.assertNotIn(
            "cacheFormat",
            role_config.role_config(PUBLIC)["providers"]["maku"].get("compatibility", {}),
        )

    def test_mcp_proxy_config_disables_oauth_and_codemode(self):
        c = role_config.role_config(PUBLIC, mcp_proxy_url="http://127.0.0.1:9999/mcp")
        srv = c["mcp"]["servers"]["platform"]
        self.assertEqual(srv["type"], "remote")
        self.assertFalse(srv["oauth"])
        self.assertFalse(srv["codemode"])

    def test_browser_server_beside_the_platform(self):
        env = {**PUBLIC, "BROWSER_MCP_URL": "http://127.0.0.1:9223/mcp", "SCREENSHOTS_VISION": "1"}
        c = role_config.role_config(env, mcp_proxy_url="http://127.0.0.1:41000/mcp")
        self.assertEqual(set(c["mcp"]["servers"]), {"platform", "browser"})
        self.assertEqual(c["mcp"]["servers"]["browser"],
                         {"type": "remote", "url": "http://127.0.0.1:9223/mcp", "oauth": False, "codemode": False})
        # No modality key: OpenCode forwards images without one (screenshots ledger L4).
        self.assertNotIn("modalities", c["providers"]["maku"]["models"]["agent-default"])

    def test_no_browser_without_a_loopback_url(self):
        self.assertNotIn("mcp", role_config.role_config(PUBLIC))
        env = {**PUBLIC, "BROWSER_MCP_URL": "http://10.0.0.1:9223/mcp"}
        self.assertNotIn("mcp", role_config.role_config(env))

    def test_cluster_server_beside_the_platform(self):
        c = role_config.role_config({**PUBLIC, "ROLE": "triager"}, mcp_proxy_url="http://127.0.0.1:41000/mcp",
                                    cluster_proxy_url="http://127.0.0.1:41001/mcp")
        self.assertEqual(set(c["mcp"]["servers"]), {"platform", "cluster"})
        self.assertEqual(c["mcp"]["servers"]["cluster"],
                         {"type": "remote", "url": "http://127.0.0.1:41001/mcp", "oauth": False, "codemode": False})

    def test_no_cluster_server_without_its_proxy(self):
        c = role_config.role_config(PUBLIC, mcp_proxy_url="http://127.0.0.1:41000/mcp")
        self.assertEqual(set(c["mcp"]["servers"]), {"platform"})

    def test_real_opencode_accepts_generated_v2_config(self):
        tmp = tempfile.mkdtemp(prefix="oc-role-cfg-")
        paths = oc_config.workspace_paths(tmp)
        cfg = role_config.role_config(INTERNAL, rules="stay focused", mcp_proxy_url="http://127.0.0.1:9999/mcp")
        oc_config.write_config(paths["config"], cfg)
        env = {
            "PATH": os.environ.get("PATH", "/usr/local/bin:/usr/bin:/bin"),
            "HOME": paths["home"],
            "XDG_CONFIG_HOME": paths["config"],
            "XDG_DATA_HOME": paths["data"],
            "XDG_STATE_HOME": paths["state"],
            "XDG_CACHE_HOME": paths["cache"],
            "OPENCODE_CONFIG_DIR": paths["config"],
            "OPENCODE_DISABLE_CLAUDE_CODE": "1",
            "MAKU_LLM_API_KEY": "placeholder",
        }
        proc = subprocess.run(["/usr/local/bin/opencode", "debug", "config"], env=env, capture_output=True, text=True, timeout=20, check=True)
        docs = json.loads(proc.stdout)
        doc = next(d["info"] for d in docs if d.get("type") == "document")
        self.assertEqual(doc["update"], "disable")
        self.assertFalse(doc["automations"])
        self.assertEqual(doc["providers"]["maku"]["compatibility"]["cacheFormat"], "anthropic")
        self.assertEqual(doc["mcp"]["servers"]["platform"]["codemode"], False)
        # OpenCode keeps the skill files' allow and write denies as written, after the base external_directory deny.
        perms = doc["agents"]["implementer"]["permissions"]
        self.assertEqual(perms[-len(role_config.SKILL_FILES_RULES):], list(role_config.SKILL_FILES_RULES))
        self.assertIn({"action": "question", "resource": "*", "effect": "deny"}, perms)
        self.assertNotIn(role_config.SKILL_FILES_RULE, doc["agents"]["triager"]["permissions"])
        self.assertIn({"action": "question", "resource": "*", "effect": "deny"}, doc["agents"]["triager"]["permissions"])


class SkillsTest(unittest.TestCase):
    def test_every_role_denies_the_harness_skill_feature(self):
        for role in ("implementer", "tester", "reviewer", "triager", "search", "nonsense"):
            perms = role_config._role_permissions(role)
            last = [r for r in perms if r["action"] in ("skill", "*")][-1]
            self.assertEqual(last["effect"], "deny", role)

    def test_skill_roles_may_read_the_extracted_skills(self):
        for role, want in (("implementer", True), ("tester", True), ("reviewer", True), ("triager", False), ("search", False)):
            perms = role_config._role_permissions(role)
            self.assertEqual(role_config.SKILL_FILES_RULE in perms, want, role)
            if want:  # last matching rule wins: the allow comes after the base deny
                self.assertGreater(perms.index(role_config.SKILL_FILES_RULE),
                                   perms.index({"action": "external_directory", "resource": "*", "effect": "deny"}))


    def test_skill_roles_may_never_write_the_extracted_skills(self):
        path = "/workspace/skills/db/scripts/check.sh"
        for role in ("implementer", "tester", "reviewer"):
            perms = role_config._role_permissions(role, test_paths=["**"])
            for action in ("edit", "write", "patch"):
                # last matching rule wins: the deny must come after every allow the role holds
                last = [r for r in perms if r["action"] == action and fnmatch.fnmatch(path, r["resource"].replace("**", "*"))][-1]
                self.assertEqual(last, {"action": action, "resource": "/workspace/skills/**", "effect": "deny"}, (role, action))


if __name__ == "__main__":
    unittest.main()
