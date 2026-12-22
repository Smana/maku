"""codex_config: the Codex home a run gets."""
import os
import stat
import tempfile
import tomllib
import unittest

import codex_config


class ConfigTest(unittest.TestCase):
    def write(self, **more):
        home = os.path.join(tempfile.mkdtemp(), "home")
        codex_config.write_home(home, **{"model": "tier-standard", "base_url": "http://gw:8080/m/tier-standard/v1",
                                         "token_file": "/run/agent/model/token", "mcp_servers": {}, **more})
        with open(os.path.join(home, "config.toml"), "rb") as f:
            return home, tomllib.load(f)

    def test_one_provider_and_nothing_that_calls_home(self):
        _, cfg = self.write()
        self.assertEqual((cfg["model"], cfg["model_provider"], cfg["web_search"]), ("tier-standard", "gateway", "disabled"))
        self.assertEqual(cfg["model_providers"], {"gateway": {
            "name": "gateway", "base_url": "http://gw:8080/m/tier-standard/v1", "wire_api": "responses", "supports_websockets": False,
            "auth": {"command": "/bin/cat", "args": ["/run/agent/model/token"], "refresh_interval_ms": 60000}}})
        self.assertFalse(cfg["analytics"]["enabled"] or cfg["feedback"]["enabled"] or cfg["check_for_update_on_startup"])
        self.assertEqual(cfg["otel"], {"exporter": "none", "trace_exporter": "none", "metrics_exporter": "none"})

    def test_a_command_never_runs_in_a_login_shell(self):
        _, cfg = self.write()
        self.assertIs(cfg["allow_login_shell"], False)

    def test_a_shell_can_never_be_fed_after_its_approval(self):
        _, cfg = self.write()
        self.assertIs(cfg["features"]["unified_exec_tty"], False)

    def test_every_mcp_server_asks_for_every_call(self):
        _, cfg = self.write(mcp_servers={"platform": "http://127.0.0.1:1/mcp", "cluster": "http://127.0.0.1:2/mcp"})
        self.assertEqual({n: s["default_tools_approval_mode"] for n, s in cfg["mcp_servers"].items()},
                         {"platform": "prompt", "cluster": "prompt"})

    def test_files_are_the_runs_alone(self):
        home, _ = self.write()
        for name in ("config.toml", "models.json"):
            self.assertEqual(stat.S_IMODE(os.stat(os.path.join(home, name)).st_mode), 0o600)


if __name__ == "__main__":
    unittest.main()
