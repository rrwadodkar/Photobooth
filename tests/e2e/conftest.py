"""Pytest & Playwright fixtures for full-stack Photobooth E2E tests.

Starts (unless already running via env / dev server):
- The compiled Go API binary (`api/photobooth-api.exe`) on :8080 with isolated
  temporary storage, talking to PostgreSQL (:5432) and Redis (:6379).
- The Vite dev server (`frontend/`) on :5173 proxying `/api/v1` -> :8080.
- A local Mock Vision AI HTTP server (OpenAI-compatible + Ollama endpoints)
  for testing multi-backend connection probing & persistence on the Settings page.
"""
from __future__ import annotations

import http.server
import json
import os
import socketserver
import subprocess
import tempfile
import threading
import time
import urllib.error
import urllib.request
import uuid
from pathlib import Path
from typing import Any, Dict, Generator, List

import pytest
import requests
from playwright.sync_api import Browser, BrowserContext, Page, sync_playwright

from media_helper import prepare_e2e_fixtures

ROOT_DIR = Path(__file__).resolve().parents[2]
API_DIR = ROOT_DIR / "api"
FRONTEND_DIR = ROOT_DIR / "frontend"

API_ORIGIN = os.environ.get("E2E_API_ORIGIN", "http://127.0.0.1:8080")
API_BASE = f"{API_ORIGIN}/api/v1"
FRONTEND_URL = os.environ.get("E2E_FRONTEND_URL", "http://127.0.0.1:5173")


def _wait_http(url: str, timeout: float = 45.0) -> None:
    deadline = time.time() + timeout
    last_err = ""
    while time.time() < deadline:
        try:
            with urllib.request.urlopen(url, timeout=2) as resp:
                if 200 <= resp.status < 500:
                    return
        except Exception as exc:  # noqa: BLE001
            last_err = str(exc)
        time.sleep(0.35)
    raise RuntimeError(f"Timed out waiting for {url}: {last_err}")


def _is_up(url: str) -> bool:
    try:
        with urllib.request.urlopen(url, timeout=1.5) as resp:
            return 200 <= resp.status < 500
    except Exception:
        return False


def _kill_tree(proc: subprocess.Popen | None) -> None:
    if proc is None or proc.poll() is not None:
        return
    if os.name == "nt":
        subprocess.run(
            ["taskkill", "/F", "/T", "/PID", str(proc.pid)],
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            check=False,
        )
    else:
        proc.terminate()
    try:
        proc.wait(timeout=5)
    except Exception:
        proc.kill()


class _MockVisionHandler(http.server.BaseHTTPRequestHandler):
    """Minimal mock server speaking both Ollama and OpenAI-compatible vision APIs."""

    requests_seen: List[Dict[str, Any]] = []
    expected_token: str = ""

    def log_message(self, format: str, *args: Any) -> None:  # noqa: A002
        return

    def _send_json(self, status: int, body: dict) -> None:
        raw = json.dumps(body).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def do_GET(self) -> None:  # noqa: N802
        auth = self.headers.get("Authorization", "")
        self.__class__.requests_seen.append({"method": "GET", "path": self.path, "auth": auth})
        if self.__class__.expected_token and auth != f"Bearer {self.__class__.expected_token}":
            self._send_json(401, {"error": "invalid bearer token"})
            return

        if self.path.startswith("/v1/models"):
            self._send_json(
                200,
                {
                    "object": "list",
                    "data": [
                        {"id": "mock-lmstudio-vision", "object": "model"},
                        {"id": "qwen2.5-vl-7b-instruct", "object": "model"},
                    ],
                },
            )
            return
        if self.path.startswith("/api/tags"):
            self._send_json(
                200,
                {"models": [{"name": "llava:7b"}, {"name": "llama3.2-vision:11b"}]},
            )
            return
        self._send_json(404, {"error": "not found"})

    def do_POST(self) -> None:  # noqa: N802
        length = int(self.headers.get("Content-Length", "0") or 0)
        _ = self.rfile.read(length) if length > 0 else b""
        if self.path.startswith("/v1/chat/completions"):
            self._send_json(
                200,
                {
                    "choices": [
                        {
                            "message": {
                                "content": 'Sunny outdoor snapshot.\n```json\n{"tags": ["outdoor", "sunny"]}\n```'
                            }
                        }
                    ]
                },
            )
            return
        if self.path.startswith("/api/generate"):
            self._send_json(
                200,
                {"response": 'Scenic portrait.\n```json\n{"tags": ["portrait"]}\n```'},
            )
            return
        self._send_json(404, {"error": "not found"})


class _ReusableTCPServer(socketserver.ThreadingMixIn, http.server.HTTPServer):
    allow_reuse_address = True
    daemon_threads = True


@pytest.fixture(scope="session")
def mock_ai_server() -> Generator[Dict[str, Any], None, None]:
    _MockVisionHandler.requests_seen = []
    _MockVisionHandler.expected_token = ""
    host = os.environ.get("E2E_MOCK_AI_HOST", "127.0.0.1")
    bind_host = "0.0.0.0" if host != "127.0.0.1" else "127.0.0.1"
    srv = _ReusableTCPServer((bind_host, 0), _MockVisionHandler)
    port = srv.server_address[1]
    thread = threading.Thread(target=srv.serve_forever, daemon=True)
    thread.start()
    yield {
        "port": port,
        "openai_url": f"http://{host}:{port}/v1",
        "ollama_url": f"http://{host}:{port}",
        "handler": _MockVisionHandler,
    }
    srv.shutdown()
    srv.server_close()


@pytest.fixture(scope="session")
def app_stack() -> Generator[Dict[str, str], None, None]:
    api_proc = None
    fe_proc = None
    tmp_storage = tempfile.TemporaryDirectory(prefix="photobooth_e2e_storage_")

    if not _is_up(f"{API_ORIGIN}/healthz"):
        exe_path = API_DIR / ("photobooth-api.exe" if os.name == "nt" else "photobooth-api")
        if not exe_path.exists():
            subprocess.run(["go", "build", "-o", str(exe_path), "./cmd/main.go"], cwd=str(API_DIR), check=True)
        env = os.environ.copy()
        env.setdefault("DB_URL", "postgres://admin:secretpassword@localhost:5432/openphoto?sslmode=disable")
        env.setdefault("REDIS_ADDR", "localhost:6379")
        env.setdefault("JWT_SECRET", "a_secure_jwt_secret_from_vault_12345")
        env["STORAGE_PATH"] = tmp_storage.name
        env["LIBRARY_DIR"] = ""
        api_proc = subprocess.Popen(
            [str(exe_path)],
            cwd=str(API_DIR),
            env=env,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
        )
        _wait_http(f"{API_ORIGIN}/readyz", timeout=30.0)

    if not _is_up(FRONTEND_URL):
        npm_bin = "npm.cmd" if os.name == "nt" else "npm"
        fe_proc = subprocess.Popen(
            [npm_bin, "run", "dev", "--", "--host", "127.0.0.1", "--port", "5173", "--strictPort"],
            cwd=str(FRONTEND_DIR),
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
        )
        _wait_http(FRONTEND_URL, timeout=45.0)

    yield {
        "api_origin": API_ORIGIN,
        "api_base": API_BASE,
        "frontend_url": FRONTEND_URL,
        "storage_dir": tmp_storage.name,
    }

    _kill_tree(fe_proc)
    _kill_tree(api_proc)
    tmp_storage.cleanup()


@pytest.fixture(scope="session")
def test_media() -> Generator[Dict[str, Path], None, None]:
    with tempfile.TemporaryDirectory(prefix="photobooth_e2e_media_") as d:
        yield prepare_e2e_fixtures(Path(d))


@pytest.fixture(scope="session")
def browser(app_stack: Dict[str, str]) -> Generator[Browser, None, None]:
    headless = os.environ.get("E2E_HEADED", "0") != "1"
    with sync_playwright() as p:
        br = p.chromium.launch(headless=headless)
        yield br
        br.close()


def create_user_session(api_base: str) -> Dict[str, str]:
    """Register and log in a fresh unique user via API and return credentials + JWT."""
    uid = uuid.uuid4().hex[:8]
    username = f"e2e_{uid}"
    email = f"{username}@example.com"
    password = f"Pass!{uid}99"
    r1 = requests.post(
        f"{api_base}/auth/register",
        json={"username": username, "email": email, "password": password},
        timeout=15,
    )
    assert r1.status_code in (200, 201), f"register failed: {r1.status_code} {r1.text}"
    r2 = requests.post(
        f"{api_base}/auth/login",
        json={"username": username, "password": password},
        timeout=15,
    )
    assert r2.status_code == 200, f"login failed: {r2.status_code} {r2.text}"
    token = r2.json()["token"]
    return {"username": username, "email": email, "password": password, "token": token}


@pytest.fixture
def authed_page(browser: Browser, app_stack: Dict[str, str]) -> Generator[tuple[Page, Dict[str, str]], None, None]:
    """Fresh browser context pre-authenticated with a brand-new user and console error trap."""
    user = create_user_session(app_stack["api_base"])
    ctx = browser.new_context(viewport={"width": 1366, "height": 900}, accept_downloads=True)
    page = ctx.new_page()
    errors: List[str] = []
    page.on("pageerror", lambda err: errors.append(f"pageerror: {err}"))

    page.goto(app_stack["frontend_url"], wait_until="domcontentloaded")
    page.evaluate(
        "([t, u]) => { localStorage.setItem('photobooth_token', t); localStorage.setItem('photobooth_user', u); }",
        [user["token"], user["username"]],
    )
    page.reload(wait_until="domcontentloaded")
    page.wait_for_selector(".brand", state="visible", timeout=15000)

    yield page, user

    ctx.close()
    assert not errors, f"Unhandled JS errors during test: {errors}"
