import os
import unittest
from unittest.mock import MagicMock, patch

import requests

from core.models import ModelManager
from core.providers import (
    BackendConfig,
    InferenceError,
    generate_vision,
    load_backends_from_env,
    normalize_provider,
    sniff_mime,
)
from tasks.worker import process_task


class ModelManagerAndProvidersTests(unittest.TestCase):
    def test_provider_aliases_and_mime_sniffing(self):
        self.assertEqual(normalize_provider("LM-Studio"), "lmstudio")
        self.assertEqual(normalize_provider("llama.cpp"), "llamacpp")
        self.assertEqual(normalize_provider("llama-server"), "llamacpp")
        self.assertEqual(normalize_provider("vllm"), "vllm")
        self.assertEqual(normalize_provider("koboldcpp"), "openai_compatible")
        self.assertEqual(sniff_mime(b"\xff\xd8\xff\xe0"), "image/jpeg")
        self.assertEqual(sniff_mime(b"\x89PNG\r\n\x1a\n"), "image/png")
        self.assertEqual(sniff_mime(b"RIFF1234WEBP"), "image/webp")

    @patch("core.models._generate")
    def test_scene_description_strips_json_tags_block(self, mock_generate):
        mock_generate.return_value = (
            "A sunny beach at golden hour with waves.\n\n"
            '```json\n{"tags": ["beach", "sunset", "ocean"]}\n```'
        )
        mgr = ModelManager(backends=[BackendConfig("ollama", "http://localhost:11434", "llava:7b")])
        result = mgr.get_scene_description(b"\xff\xd8\xffdemo")
        self.assertEqual(result["tags"], ["beach", "sunset", "ocean"])
        self.assertEqual(result["description"], "A sunny beach at golden hour with waves.")

    @patch("core.providers.requests.post")
    def test_lmstudio_openai_compatible_payload_and_auth(self, mock_post):
        mock_resp = MagicMock()
        mock_resp.json.return_value = {
            "choices": [{"message": {"content": "A cat on a sofa."}}]
        }
        mock_resp.raise_for_status.return_value = None
        mock_post.return_value = mock_resp

        cfg = BackendConfig(
            provider="lmstudio",
            base_url="http://localhost:1234/v1",
            model="qwen2-vl-7b",
            api_key="secret-key",
        )
        text, used = generate_vision("Describe", b"\x89PNG\r\n\x1a\n123", backends=[cfg])
        self.assertEqual(text, "A cat on a sofa.")
        self.assertIn("lmstudio:qwen2-vl-7b", used)

        call_url = mock_post.call_args.args[0]
        call_headers = mock_post.call_args.kwargs["headers"]
        call_json = mock_post.call_args.kwargs["json"]
        self.assertEqual(call_url, "http://localhost:1234/v1/chat/completions")
        self.assertEqual(call_headers["Authorization"], "Bearer secret-key")
        image_url = call_json["messages"][0]["content"][1]["image_url"]["url"]
        self.assertTrue(image_url.startswith("data:image/png;base64,"))

    @patch("core.providers.requests.get")
    @patch("core.providers.requests.post")
    def test_llamacpp_auto_model_discovery_and_fallback(self, mock_post, mock_get):
        # Primary (ollama) fails; fallback (llamacpp) queries /v1/models and succeeds.
        models_resp = MagicMock()
        models_resp.json.return_value = {"data": [{"id": "minicpm-v-2.6"}]}
        models_resp.raise_for_status.return_value = None
        mock_get.return_value = models_resp

        llamacpp_resp = MagicMock()
        llamacpp_resp.json.return_value = {
            "choices": [{"message": {"content": [{"type": "text", "text": "Mountain hike."}]}}]
        }
        llamacpp_resp.raise_for_status.return_value = None

        mock_post.side_effect = [
            requests.ConnectionError("ollama down"),
            llamacpp_resp,
        ]

        backends = [
            BackendConfig("ollama", "http://localhost:11434", "llava:7b"),
            BackendConfig("llamacpp", "http://localhost:8081", "auto"),
        ]
        text, used = generate_vision("Describe", b"\xff\xd8\xffabc", backends=backends)
        self.assertEqual(text, "Mountain hike.")
        self.assertIn("llamacpp", used)
        self.assertEqual(mock_post.call_args_list[1].args[0], "http://localhost:8081/v1/chat/completions")
        self.assertEqual(mock_post.call_args_list[1].kwargs["json"]["model"], "minicpm-v-2.6")

    def test_load_backends_from_env_endpoints_and_fallbacks(self):
        with patch.dict(
            os.environ,
            {
                "INFERENCE_ENDPOINTS": '[{"provider":"lmstudio","base_url":"http://127.0.0.1:1234/v1","model":"llava"},{"provider":"llama.cpp","base_url":"http://127.0.0.1:8081/v1","model":"auto"}]'
            },
            clear=False,
        ):
            backends = load_backends_from_env()
            self.assertEqual([b.provider for b in backends], ["lmstudio", "llamacpp"])
            self.assertEqual(backends[0].model, "llava")

        with patch.dict(
            os.environ,
            {
                "INFERENCE_ENDPOINTS": "",
                "INFERENCE_PROVIDER": "ollama",
                "INFERENCE_FALLBACK_PROVIDERS": "lmstudio,llama.cpp,vllm",
            },
            clear=False,
        ):
            backends = load_backends_from_env()
            self.assertEqual([b.provider for b in backends], ["ollama", "lmstudio", "llamacpp", "vllm"])

    @patch("core.providers.requests.post", side_effect=requests.ConnectionError("all down"))
    def test_all_backends_fail_raises_inference_error(self, _mock_post):
        with self.assertRaises(InferenceError):
            generate_vision("Describe", b"\xff\xd8\xff", backends=[BackendConfig("ollama", "http://bad:11434", "llava")])

    @patch("core.models._generate", return_value="Two people smiling.")
    def test_process_task_forwards_provider_override(self, mock_gen):
        res = process_task("faces", b"\xff\xd8\xff", provider="lmstudio", model="qwen-vl")
        self.assertEqual(res["status"], "completed")
        self.assertEqual(res["faces"]["description"], "Two people smiling.")
        self.assertEqual(mock_gen.call_args.kwargs["provider"], "lmstudio")
        self.assertEqual(mock_gen.call_args.kwargs["model"], "qwen-vl")

    @patch("core.providers.requests.post")
    def test_process_task_uses_config_override_with_fallback(self, mock_post):
        ok_resp = MagicMock()
        ok_resp.json.return_value = {"choices": [{"message": {"content": "Forest trail."}}]}
        ok_resp.raise_for_status.return_value = None
        mock_post.side_effect = [requests.ConnectionError("primary down"), ok_resp]

        res = process_task(
            "scene",
            b"\xff\xd8\xff",
            config={
                "provider": "ollama",
                "base_url": "http://localhost:11434",
                "model": "llava:7b",
                "fallback_providers": ["lmstudio"],
            },
        )
        self.assertEqual(res["status"], "completed")
        self.assertEqual(res["scene"]["description"], "Forest trail.")
        self.assertEqual(mock_post.call_args_list[1].args[0], "http://host.docker.internal:1234/v1/chat/completions")

    @patch("core.providers.requests.post")
    def test_auto_provider_forwards_configured_model(self, mock_post):
        ok_resp = MagicMock()
        ok_resp.json.return_value = {"response": "Outdoor park."}
        ok_resp.raise_for_status.return_value = None
        mock_post.return_value = ok_resp

        text, used = generate_vision(
            "Describe",
            b"\xff\xd8\xffabc",
            config_override={"provider": "auto", "model": "llava:13b", "timeout_seconds": 90},
        )
        self.assertEqual(text, "Outdoor park.")
        self.assertIn("llava:13b", used)
        self.assertEqual(mock_post.call_args.kwargs["json"]["model"], "llava:13b")


if __name__ == "__main__":
    unittest.main()
