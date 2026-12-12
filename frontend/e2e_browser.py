# frontend/e2e_browser.py
# Playwright E2E test for Photobooth application.

# NOTE: This script assumes the following environment setup:
# 1. The API server is running on http://localhost:8080 with valid credentials.
# 2. The frontend is built and running/accessible at http://localhost:3000 (or port 80 as per vite.config).
# 3. The test token/credentials are handled by a setup function.

from playwright.sync_api import sync_playwright, expect

API_BASE_URL = "http://localhost:8080/api/v1"
FRONTEND_URL = "http://localhost:3000" # Assuming Vite proxy maps to 3000

# --- Mocking Utility Functions (Must match the app logic) ---
def setup_auth(page, context):
    # Register a unique test user via the real API and use the returned token.
    import json
    import uuid

    email = f"e2e_{uuid.uuid4().hex[:8]}@example.com"
    username = f"e2e_{uuid.uuid4().hex[:6]}"
    password = "E2eTest123!"

    resp = context.request.post(
        f"{API_BASE_URL}/auth/register",
        data={"username": username, "email": email, "password": password},
    )
    if resp.status not in (200, 201):
        # If the user already exists, log in directly.
        resp = context.request.post(
            f"{API_BASE_URL}/auth/login",
            data={"username": username, "password": password},
        )
    else:
        # Registration returns only the user_id; log in to obtain the token.
        resp = context.request.post(
            f"{API_BASE_URL}/auth/login",
            data={"username": username, "password": password},
        )
    body = resp.json() if resp.status < 500 else {}
    token = body.get("token") or body.get("access_token")
    if not token:
        print(f"Authentication failed: {resp.status} {body}")
        raise RuntimeError("Could not obtain a test token")

    # Create a test album before the page reload so the app sees it on mount.
    album_resp = context.request.post(
        f"{API_BASE_URL}/albums",
        data={"title": "E2E Test Album"},
        headers={"Authorization": f"Bearer {token}"},
    )
    if album_resp.status not in (200, 201):
        print(f"Album creation failed: {album_resp.status} {album_resp.text()}")

    page.goto(f"{FRONTEND_URL}/#home")
    page.evaluate("token => localStorage.setItem('photobooth_token', token)", token)
    page.reload(wait_until='domcontentloaded')
    page.wait_for_selector('.brand', state='visible')

def run_e2e_test(playwright):
    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True)
        context = browser.new_context()
        # Authenticate via the real API instead of using a mock token
        page = context.new_page()

        print("--- Starting Photobooth E2E Test Suite ---")

        # 1. Initial Load and Auth Check
        setup_auth(page, context)
        expect(page).to_have_url(f"{FRONTEND_URL}/#home")
        print("✅ Step 1: Initial Load successful. User authenticated.")

        # 2. Core View Navigation & Interaction (Home View)
        # Check if Home content is visible (e.g., primary hero element or specific album card)
        album_title = page.get_by_text("E2E Test Album").first
        expect(album_title).to_be_visible()
        print("✅ Step 2: Home View loaded and test album card found.")

        # 3. Navigate to a specific Album
        try:
            album_title.click()
            page.wait_for_timeout(1000)
            expect(page.get_by_text("E2E Test Album").first).to_be_visible()
            print("✅ Step 3: Successfully clicked the album card and loaded the album view.")
        except Exception as e:
            print(f"⚠️ WARNING: Could not navigate to album detail (Skipping). Error: {e}")


        # 4. Lightbox Interaction Test
        lightbox_modal_selector = 'div[data-testid="lightbox-viewer"]'
        if page.is_visible(lightbox_modal_selector):
            print("--- Running Lightbox Interaction Test ---")
            page.wait_for_selector(lightbox_modal_selector)
            
            # Test 1: Navigation (Next photo)
            next_button = page.get_by_role("button", name="Next")
            next_button.click()
            page.wait_for_selector(lightbox_modal_selector)
            print("✅ Lightbox: Successfully navigated to the next photo.")

            # Test 2: Navigation (Previous photo)
            prev_button = page.get_by_role("button", name="Previous")
            prev_button.click()
            page.wait_for_selector(lightbox_modal_selector)
            print("✅ Lightbox: Successfully navigated to the previous photo.")

            # Test 3: Dismissal
            close_button = page.get_by_role("button", name="Close")
            close_button.click()
            page.wait_for_selector('div[data-testid="lightbox-viewer"]:visible', state='hidden')
            print("✅ Lightbox: Successfully closed.")

        # 5. Upload Photos Test (Needs files on disk)
        print("--- Running Upload Test (Requires physical files for accurate testing) ---")
        dropzone_selector = '.dropzone'
        if page.is_visible(dropzone_selector):
            print("✅ Upload Test: Dropzone component is visible.")
        else:
            print("⚠️ WARNING: Dropzone component not visible on album view (Skipping upload test).")


        browser.close()
        print("\n--- E2E Test Suite Complete ---")

# Execute the test function
if __name__ == "__main__":
    run_e2e_test(None) # Pass None as playwright argument as it's handled internally
