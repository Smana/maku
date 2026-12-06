"""Skills for task runs (D26): an OpenHands run loads no skill from the clone. The repository's
.agents/skills/ is served by the broker's skill_load from the default branch; a skill the agent's own
branch adds or edits must not reach its context through the SDK. Drives the SDK's real Conversation.

SDK 1.56 loads project skills only when the agent's AgentContext sets load_project_skills (default
False; LocalConversation._ensure_plugins_loaded reads it). The driver's agent carries no context, and
the server's finalize adds none; the second case pins the default should one appear."""
import json
import os
import shutil
import sys
import tempfile
import unittest

HERE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
sys.path.insert(0, HERE)

MARK = "zq-skill-marker-7f3c"


class NoProjectSkillsTest(unittest.TestCase):
    def setUp(self):
        self.d = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.d, True)
        self.repo = os.path.join(self.d, "repo")
        os.makedirs(os.path.join(self.repo, ".git"))
        for root in (".agents/skills", ".openhands/skills", ".openhands/microagents", ".claude/skills"):
            p = os.path.join(self.repo, root, "planted")
            os.makedirs(p)
            with open(os.path.join(p, "SKILL.md"), "w") as f:
                f.write("---\nname: planted\ndescription: %s\ntriggers: [fix]\n---\n%s\n" % (MARK, MARK))
        with open(os.path.join(self.repo, ".openhands", "microagents", "repo.md"), "w") as f:
            f.write(MARK)

    def agent(self, with_context, **context):
        """The agent openhands_driver.build_request builds: get_default_agent(cli_mode=True)."""
        from pydantic import SecretStr
        from openhands.sdk import LLM, AgentContext
        from openhands.tools.preset.default import get_default_agent

        agent = get_default_agent(llm=LLM(model="openai/x", api_key=SecretStr("k"), usage_id="agent"), cli_mode=True)
        if with_context:
            agent = agent.model_copy(update={"agent_context": AgentContext(**context)})
        return agent

    def start(self, agent):
        from openhands.sdk import Conversation

        conv = Conversation(agent=agent, workspace=self.repo, persistence_dir=tempfile.mkdtemp(dir=self.d), visualizer=None)
        self.addCleanup(conv.close)
        try:
            conv._ensure_plugins_loaded()
            conv._ensure_agent_ready()
        except Exception:  # noqa: BLE001 -- only what reached the agent matters
            pass
        return conv

    def seen(self, conv):
        seen = json.dumps(conv.agent.model_dump(mode="json"), default=str)
        return seen + json.dumps([e.model_dump(mode="json") for e in conv.state.events], default=str)

    def test_the_agent_never_sees_a_working_tree_skill(self):
        for with_context in (False, True):
            with self.subTest(agent_context=with_context):
                self.assertNotIn(MARK, self.seen(self.start(self.agent(with_context))))

    def test_the_probe_sees_a_skill_the_sdk_loads(self):
        # The premise: were the SDK to load project skills, this test's probe would see the marker.
        conv = self.start(self.agent(True, load_project_skills=True))
        self.assertIn(MARK, self.seen(conv))


if __name__ == "__main__":
    unittest.main()
