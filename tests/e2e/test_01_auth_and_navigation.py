"""E2E tests: Auth flow (register, login, validation, logout, token expiry) and shell navigation."""
from __future__ import annotations

import re
import uuid

from playwright.sync_api import Browser, expect


def test_auth_lifecycle_and_shell_navigation(browser: Browser, app_stack: dict[str, str]) -> None:
    uid = uuid.uuid4().hex[:8]
    username = f"auth_e2e_{uid}"
    email = f"{username}@example.com"
    password = f"Secret!{uid}1"

    ctx = browser.new_context(viewport={"width": 1366, "height": 900})
    page = ctx.new_page()
    errors: list[str] = []
    page.on("pageerror", lambda err: errors.append(str(err)))

    try:
        page.goto(app_stack["frontend_url"], wait_until="domcontentloaded")
        expect(page.get_by_role("heading", name="Welcome back.")).to_be_visible()

        # 1. Empty submit triggers client validation message.
        page.get_by_role("button", name="Sign in", exact=True).click()
        expect(page.get_by_role("alert")).to_contain_text("Enter your username and password.")

        # 2. Invalid credentials triggers backend error alert.
        page.locator("#auth-username").fill(f"nonexistent_{uid}")
        page.locator("#auth-password").fill("wrongpass123")
        page.get_by_role("button", name="Sign in", exact=True).click()
        expect(page.get_by_role("alert")).to_be_visible(timeout=8000)

        # 3. Switch to Register mode and create an account via UI.
        page.get_by_role("button", name="Create an account").click()
        expect(page.get_by_role("heading", name="Make your library home.")).to_be_visible()

        page.locator("#auth-username").fill(username)
        page.locator("#auth-email").fill(email)
        page.locator("#auth-password").fill(password)
        page.get_by_role("button", name="Create account", exact=True).click()

        # Redirects into authenticated Shell -> Home view.
        page.wait_for_selector(".brand", state="visible", timeout=15000)
        expect(page.locator(".account__name")).to_have_text(username)
        expect(page.locator(".storage__size")).to_contain_text("0 photos")

        # 4. Sidebar navigation across all 7 main views.
        for label, heading in [
            ("Albums", "Albums"),
            ("People", "People"),
            ("Memories", "Memories"),
            ("Timeline", "Timeline"),
            ("Places", "Places"),
            ("Settings", "Settings"),
            ("Home", None),
        ]:
            page.locator("nav.nav").get_by_role("button", name=re.compile(rf"^{label}")).click()
            if heading:
                expect(page.get_by_role("heading", name=heading, exact=True)).to_be_visible(timeout=8000)
            else:
                expect(page.locator("#hero-title")).to_be_visible(timeout=8000)

        # Ctrl+K focuses the top search bar.
        page.keyboard.press("Control+k")
        expect(page.locator("header.topbar input[type='search']")).to_be_focused()

        # 4b. Trigger "Scan mounted folder" and verify live progress bar -> completion summary + dismiss.
        poll_count = 0

        def handle_scan_route(route):
            if route.request.method == "POST":
                route.fulfill(
                    status=202,
                    content_type="application/json",
                    body='{"job_id":"00000000-0000-0000-0000-000000000001","status":"started"}',
                )
                return
            route.continue_()

        def handle_status_route(route):
            nonlocal poll_count
            poll_count += 1
            if poll_count <= 2:
                route.fulfill(
                    status=200,
                    content_type="application/json",
                    body='{"status":"running","active":true,"total":20,"seen":9,"indexed":4,"skipped":5,"failed":0,"current_folder":"/library/Vacation"}',
                )
            else:
                route.fulfill(
                    status=200,
                    content_type="application/json",
                    body='{"status":"completed","active":false,"total":20,"seen":20,"indexed":8,"skipped":12,"failed":0}',
                )

        page.route("**/api/v1/scan", handle_scan_route)
        page.route("**/api/v1/scan/status", handle_status_route)
        page.get_by_role("button", name="Scan mounted folder").click()

        scan_panel = page.get_by_role("status", name="Library scan progress")
        expect(scan_panel).to_be_visible(timeout=8000)
        expect(scan_panel).to_contain_text("45%", timeout=8000)
        expect(scan_panel).to_contain_text("/library/Vacation")
        expect(scan_panel).to_contain_text("Folder scan complete", timeout=8000)
        expect(scan_panel).to_contain_text("20 / 20 files checked")
        expect(scan_panel).to_contain_text("8 newly indexed")
        scan_panel.get_by_role("button", name="Dismiss scan summary").click()
        expect(scan_panel).to_be_hidden()
        page.unroute("**/api/v1/scan")
        page.unroute("**/api/v1/scan/status")

        # 5. Sign out -> returns to Auth -> sign back in with created credentials.
        page.get_by_role("button", name="Sign out", exact=True).click()
        expect(page.get_by_role("heading", name="Welcome back.")).to_be_visible(timeout=8000)

        page.locator("#auth-username").fill(username)
        page.locator("#auth-password").fill(password)
        page.get_by_role("button", name="Sign in", exact=True).click()
        page.wait_for_selector(".brand", state="visible", timeout=15000)
        expect(page.locator(".account__name")).to_have_text(username)

        # 6. Invalid / expired token gracefully sends user back to Auth.
        page.evaluate("() => localStorage.setItem('photobooth_token', 'invalid.jwt.token')")
        page.reload(wait_until="domcontentloaded")
        expect(page.get_by_role("heading", name="Welcome back.")).to_be_visible(timeout=10000)
    finally:
        ctx.close()
        assert not errors, f"Unhandled JS errors: {errors}"
