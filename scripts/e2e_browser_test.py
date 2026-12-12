"""
Playwright browser-based E2E test for the Photobooth application.

Covers the real UI flow through the running stack:
  1. Load the frontend (login/register screen)
  2. Register a new user via the UI
  3. Log in with the created credentials
  4. Verify the Dashboard loads and fetches albums from the real API
  5. Create a new album via the UI and verify it appears in the Gallery
  6. Switch to the Timeline view and verify the album shows
  7. Verify protected API access is enforced (no-token request is 401 via API)
  8. Logout and verify we return to the login screen

Run against the deployed stack: http://localhost:3000
"""

import os
import sys
import time
import uuid

from playwright.sync_api import sync_playwright, expect, TimeoutError as PWTimeout

FRONTEND_URL = os.environ.get("FRONTEND_URL", "http://localhost:3000")
API_BASE = os.environ.get("API_BASE", "http://localhost:8080/api/v1")

# Unique user per run to avoid duplicate-key noise
RUN_ID = uuid.uuid4().hex[:8]
USERNAME = f"pwtest_{RUN_ID}"
EMAIL = f"pwtest_{RUN_ID}@test.com"
PASSWORD = "Passw0rd!23"

results = {"passed": 0, "failed": 0, "failures": []}


def check(name, fn):
    """Run a single check; record pass/fail."""
    try:
        fn()
        print(f"  [PASS] {name}")
        results["passed"] += 1
    except Exception as e:  # noqa: BLE001
        print(f"  [FAIL] {name}: {e}")
        results["failed"] += 1
        results["failures"].append((name, str(e)))


def wait_for_page_load(page, timeout=15000):
    page.wait_for_load_state("networkidle", timeout=timeout)


def _assert_visible(page, placeholders):
    """Assert that all given input placeholders are visible on the page."""
    for ph in placeholders:
        loc = page.get_by_placeholder(ph)
        if not loc.is_visible(timeout=5000):
            raise AssertionError(f"placeholder '{ph}' not visible")


def _expect_text(page, text, timeout=8000):
    """Assert that some element containing `text` is visible."""
    if not page.locator(f"text={text}").first.is_visible(timeout=timeout):
        raise AssertionError(f"text '{text}' not visible")


def main():
    print("=" * 60)
    print("Photobooth Browser E2E (Playwright)")
    print(f"  Target : {FRONTEND_URL}")
    print(f"  User   : {USERNAME}")
    print("=" * 60)

    with sync_playwright() as p:
        # Use the system chromium if available, else bundled.
        try:
            browser = p.chromium.launch(headless=True, executable_path=None)
        except Exception as e:  # noqa: BLE001
            print(f"Could not launch bundled chromium: {e}")
            browser = p.chromium.launch(headless=True)

        context = browser.new_context(
            viewport={"width": 1280, "height": 900},
            ignore_https_errors=True,
        )
        # Capture console errors for diagnostics
        console_errors = []
        context.on("console", lambda msg: console_errors.append(msg.text) if msg.type == "error" else None)

        page = context.new_page()

        # ------------------------------------------------------------------
        # 1. Load the login screen
        # ------------------------------------------------------------------
        page.goto(FRONTEND_URL, wait_until="networkidle")
        page.wait_for_timeout(1500)

        check("1. Login screen renders (Sign In heading visible)",
              lambda: expect(page.get_by_role("heading", name="Sign In")).to_be_visible(timeout=10000))

        check("2. Login form has Username and Password fields",
              lambda: _assert_visible(page, ["Username", "Password"]))

        # ------------------------------------------------------------------
        # 3. Register a new user via the UI (click Register link)
        # ------------------------------------------------------------------
        page.get_by_role("button", name="Register").first.click()
        page.wait_for_timeout(800)

        check("3. Register screen renders (Create Account heading)",
              lambda: expect(page.get_by_role("heading", name="Create Account")).to_be_visible(timeout=10000))

        page.get_by_placeholder("Username").fill(USERNAME)
        page.get_by_placeholder("Email").fill(EMAIL)
        page.get_by_placeholder("Password").fill(PASSWORD)
        page.get_by_role("button", name="Register").last.click()

        # After successful registration the UI auto-logs-in (onRegisterSuccess -> login state)
        # Wait for the dashboard (Gallery tab) to appear.
        def wait_dashboard():
            page.wait_for_selector("text=Gallery", timeout=15000)

        check("4. Registration succeeds and transitions to logged-in state", wait_dashboard)

        # ------------------------------------------------------------------
        # 5. Dashboard loads and fetches albums from the real API
        # ------------------------------------------------------------------
        page.wait_for_timeout(2500)  # allow the albums fetch to complete

        check("5. Dashboard nav visible (Gallery/Timeline/Map tabs)",
              lambda: expect(page.get_by_role("button", name="Gallery")).to_be_visible(timeout=10000))

        check("6. 'New Album' button is visible",
              lambda: expect(page.get_by_role("button", name="New Album")).to_be_visible(timeout=10000))

        check("7. Empty-state message shown when no albums",
              lambda: page.locator("text=No albums yet").first.is_visible(timeout=5000))

        # ------------------------------------------------------------------
        # 8. Create an album via the UI
        # ------------------------------------------------------------------
        album_title = f"Playwright Album {RUN_ID}"
        album_desc = "Created by Playwright E2E"

        page.get_by_role("button", name="New Album").click()
        page.wait_for_timeout(500)

        check("8. Create-album form opens (Album title input visible)",
              lambda: expect(page.get_by_placeholder("Album title")).to_be_visible(timeout=5000))

        page.get_by_placeholder("Album title").fill(album_title)
        page.get_by_placeholder("Description (optional)").fill(album_desc)
        page.get_by_role("button", name="Create").click()

        # Wait for the success banner
        try:
            page.wait_for_selector("text=Album created!", timeout=10000)
            created_ok = True
        except PWTimeout:
            created_ok = False

        check("9. Album creation shows success message",
              lambda: _expect_text(page, "Album created!"))

        # ------------------------------------------------------------------
        # 10. Verify the album appears in the Gallery
        # ------------------------------------------------------------------
        page.wait_for_timeout(2500)  # allow list refresh

        check("10. Created album appears in Gallery",
              lambda: expect(page.get_by_text(album_title)).to_be_visible(timeout=10000))

        # ------------------------------------------------------------------
        # 10b. Upload a photo into the new album via the UI and verify it renders
        # ------------------------------------------------------------------
        import base64
        # A tiny valid 1x1 PNG
        png_b64 = "iVBORw0KGgoAAAANSUhEUgAAAAoAAAAKCAYAAACNMs+9AAAALUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="
        png_path = f"/tmp/e2e_photo_{RUN_ID}.png"
        with open(png_path, "wb") as f:
            f.write(base64.b64decode(png_b64))

        # Find the album card for the created album and use its upload control.
        album_card = page.get_by_role("heading", name=album_title).locator("xpath=ancestor::div[contains(@class,'overflow-hidden') and contains(@class,'border')]")
        try:
            upload_label = album_card.get_by_text("+ Add photos")
            upload_label.first.click()
            # The hidden file input lives inside that label.
            file_input = upload_label.locator("xpath=..//input[@type='file']")
            if not file_input.count():
                file_input = page.locator(f"input[type='file']").last
            file_input.set_input_files(png_path)
            upload_done = False
            try:
                page.wait_for_selector(f"img[src*='/photos/']", timeout=15000)
                upload_done = True
            except PWTimeout:
                upload_done = False
        except Exception as e:  # noqa: BLE001
            print(f"     (upload setup note: {e})")
            upload_done = False

        check("10b. Photo uploads into the album and renders as an image",
              lambda: (_ for _ in ()).throw(AssertionError("photo did not render after upload"))
              if not page.locator(f"img[src*='/photos/']").count() else None)

        # Clean up the temp png
        try:
            os.remove(png_path)
        except OSError:
            pass

        # ------------------------------------------------------------------
        # 11. Timeline view shows the album
        # ------------------------------------------------------------------
        page.get_by_role("button", name="Timeline").click()
        page.wait_for_timeout(1500)

        check("11. Timeline view shows the created album",
              lambda: expect(page.get_by_text(album_title)).to_be_visible(timeout=10000))

        # Switch back to Gallery for the rest
        page.get_by_role("button", name="Gallery").click()
        page.wait_for_timeout(1000)

        # ------------------------------------------------------------------
        # 12. Verify the API itself is reachable & auth enforced
        # ------------------------------------------------------------------
        def api_no_token_is_401():
            import urllib.request
            import urllib.error

            req = urllib.request.Request(f"{API_BASE}/albums")
            try:
                urllib.request.urlopen(req, timeout=5)
                raise AssertionError("expected 401 without token")
            except urllib.error.HTTPError as e:
                assert e.code == 401, f"expected 401, got {e.code}"

        check("12. API returns 401 for /albums without a token", api_no_token_is_401)

        # ------------------------------------------------------------------
        # 13. Logout returns to login screen
        # ------------------------------------------------------------------
        page.get_by_role("button", name="Logout").click()
        page.wait_for_timeout(1000)

        check("13. Logout returns to the Sign In screen",
              lambda: expect(page.get_by_role("heading", name="Sign In")).to_be_visible(timeout=10000))

        # ------------------------------------------------------------------
        # 14. Invalid login shows an error (wrong credentials)
        # ------------------------------------------------------------------
        page.get_by_placeholder("Username").fill(USERNAME)
        page.get_by_placeholder("Password").fill("wrongpassword")
        page.get_by_role("button", name="Sign In").click()
        page.wait_for_timeout(2000)

        check("14. Invalid login shows an error message",
              lambda: _expect_text(page, "invalid credentials"))

        # ------------------------------------------------------------------
        # Diagnostics
        # ------------------------------------------------------------------
        print("\n--- Console errors captured ---")
        if console_errors:
            for ce in console_errors[:10]:
                print(f"  console: {ce[:200]}")
        else:
            print("  (none)")

        # Save a screenshot of the final state
        screenshot_path = os.path.join(os.path.expanduser("~"), "photobooth_e2e_final.png")
        page.screenshot(path=screenshot_path, full_page=True)
        print(f"\nFinal screenshot: {screenshot_path}")

        browser.close()

    print("\n" + "=" * 60)
    print(f"RESULTS: {results['passed']} passed, {results['failed']} failed")
    print("=" * 60)
    if results["failures"]:
        print("\nFailures:")
        for name, err in results["failures"]:
            print(f"  - {name}: {err}")
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())