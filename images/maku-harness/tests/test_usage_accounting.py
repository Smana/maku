# SPDX-License-Identifier: Apache-2.0
"""A provider without prompt caching reports `cache_creation_tokens: null`. litellm then deletes the
attribute from the instance, and the SDK's token accounting must read that as zero, not raise: the first
model response of every run on such a provider goes through here."""

import importlib.util
import unittest


@unittest.skipUnless(importlib.util.find_spec("openhands.sdk") if importlib.util.find_spec("openhands") else None,
                     "needs the image's OpenHands SDK")
class UsageAccounting(unittest.TestCase):
    def snapshot(self, written):
        from litellm.types.utils import PromptTokensDetailsWrapper, Usage
        from openhands.sdk.llm.utils.telemetry import normalize_usage

        details = PromptTokensDetailsWrapper(cached_tokens=3, cache_creation_tokens=written)
        return details, normalize_usage(
            Usage(prompt_tokens=10, completion_tokens=5, total_tokens=15, prompt_tokens_details=details))

    def test_a_provider_without_prompt_caching_is_counted(self):
        details, got = self.snapshot(None)
        self.assertFalse(hasattr(details, "cache_creation_tokens"), "litellm stopped deleting it: drop this test")
        self.assertEqual((got.prompt_tokens, got.completion_tokens, got.cache_read_tokens, got.cache_write_tokens),
                         (10, 5, 3, 0))

    def test_a_cache_write_is_counted(self):
        _, got = self.snapshot(7)
        self.assertEqual(got.cache_write_tokens, 7)


if __name__ == "__main__":
    unittest.main()
