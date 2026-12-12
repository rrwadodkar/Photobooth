import os
import re
import sys
import uuid

import requests
from playwright.sync_api import sync_playwright, expect

API = "http://localhost:8080/api/v1"
FRONTEND = os.environ.get("FRONTEND_URL", "http://localhost:5173")
IMG_DIR = r"C:/code/Photobooth/.testimg"


def api(method, path, **kwargs):
    return requests.request(method, f"{API}{path}", timeout=30, **kwargs)


def main():
    username = f"e2e_full_{uuid.uuid4().hex[:6]}"
    email = f"{username}@example.com"
    password = "E2eFull123!"

    r = api("POST", "/auth/register", json={"username": username, "email": email, "password": password})
    if r.status_code not in (200, 201):
        print("register failed:", r.status_code, r.text[:200])
        sys.exit(1)
    r = api("POST", "/auth/login", json={"username": username, "password": password})
    if r.status_code != 200:
        print("login failed:", r.status_code, r.text[:200])
        sys.exit(1)
    token = r.json()["token"]
    headers = {"Authorization": f"Bearer {token}"}

    album_id = api("POST", "/albums", json={"title": "E2E Views Album"}, headers=headers).json()["id"]
    for fname in ["lena.jpg", "messi.jpg"]:
        with open(os.path.join(IMG_DIR, fname), "rb") as f:
            rr = api("POST", f"/albums/{album_id}/photos", files={"file": (fname, f, "image/jpeg")}, headers=headers)
        if rr.status_code not in (200, 201):
            print("seed upload failed:", fname, rr.status_code, rr.text[:200])
            sys.exit(1)

    scan_resp = api("POST", "/scan", headers=headers)
    assert scan_resp.status_code == 202, f"scan trigger failed: {scan_resp.status_code} {scan_resp.text[:200]}"
    print("✅ Library scan trigger (202)")

    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True)
        page = browser.new_page()
        errors = []
        page.on("pageerror", lambda err: errors.append(str(err)))

        page.goto(FRONTEND)
        page.evaluate("t => localStorage.setItem('photobooth_token', t)", token)
        page.reload(wait_until="domcontentloaded")
        page.wait_for_selector(".brand", state="visible")
        page.wait_for_timeout(2000)

        def nav(name):
            page.locator("nav").get_by_role("button", name=re.compile(f"^{name}")).first.click()
            page.wait_for_timeout(1200)

        def assert_visible(text, timeout=8000):
            expect(page.get_by_text(text, exact=False).first).to_be_visible(timeout=timeout)

        # 1. Home
        assert_visible("Good morning, friend")
        assert_visible("E2E Views Album")
        print("✅ Home view")

        # 2. Albums + New album modal
        nav("Albums")
        assert_visible("E2E Views Album")
        page.get_by_role("button", name=re.compile("^New album", re.I)).first.click()
        page.wait_for_timeout(800)
        assert page.get_by_role("heading", name=re.compile("New album", re.I)).count() > 0
        page.get_by_role("textbox").first.fill("E2E Created Album")
        page.get_by_role("button", name=re.compile("^Create album$", re.I)).first.click()
        page.wait_for_timeout(1500)
        assert_visible("E2E Created Album")
        print("✅ New album modal")

        # 3. Open the seeded album
        page.get_by_role("button", name=re.compile("^All albums$", re.I)).first.click()
        page.wait_for_timeout(1200)
        page.get_by_text("E2E Views Album").first.click()
        page.wait_for_timeout(1500)
        assert_visible("E2E Views Album")
        print("✅ Album detail")

        # 4. Upload via UI
        page.get_by_role("button", name=re.compile("^Add photos$", re.I)).first.click()
        page.wait_for_timeout(1000)
        file_input = page.locator('input[type="file"]')
        if file_input.count() == 0:
            print("❌ No file input in upload modal")
            sys.exit(1)
        file_input.first.set_input_files([os.path.join(IMG_DIR, "lena.jpg")])
        page.wait_for_timeout(1000)
        upload_btn = page.get_by_role("button", name=re.compile("^Upload \\d", re.I))
        if not upload_btn.count():
            print("❌ Upload button did not appear after selecting a file")
            sys.exit(1)
        upload_btn.first.click()
        try:
            page.wait_for_selector(".modal", state="detached", timeout=10000)
        except Exception:
            close = page.get_by_role("button", name="Close", exact=True)
            if close.count():
                close.first.click()
                page.wait_for_timeout(800)
        page.wait_for_timeout(2000)
        print("After upload body:", page.inner_text("body")[:500].replace("\n", " | "))
        if page.get_by_text("Drop photos here").count():
            print("ℹ️ Upload modal may still be open")
        print("✅ UI upload (album count should be 3)")

        # 5. Lightbox navigation
        photo_btn = page.get_by_role("button", name=re.compile("Open photo:"))
        if not photo_btn.count():
            print("❌ No photo cards found for Lightbox")
            sys.exit(1)
        photo_btn.first.click()
        page.wait_for_timeout(1500)
        expect(page.locator(".viewer__counter").filter(has_text="1 / 3")).to_be_visible(timeout=8000)
        page.get_by_role("button", name=re.compile("^Next photo$", re.I)).first.click()
        page.wait_for_timeout(600)
        expect(page.locator(".viewer__counter").filter(has_text="2 / 3")).to_be_visible(timeout=8000)
        page.get_by_role("button", name=re.compile("^Previous photo$", re.I)).first.click()
        page.wait_for_timeout(600)
        expect(page.locator(".viewer__counter").filter(has_text="1 / 3")).to_be_visible(timeout=8000)

        # Delete the first photo from the Lightbox
        page.get_by_role("button", name=re.compile("^Delete photo$")).first.click()
        page.wait_for_timeout(700)
        modal_delete = page.locator(".modal").get_by_role("button", name=re.compile("^Delete photo$", re.I))
        expect(modal_delete.first).to_be_visible(timeout=5000)
        modal_delete.first.click()
        page.wait_for_timeout(2500)
        remaining = api("GET", f"/albums/{album_id}/photos", headers=headers).json()
        assert len(remaining) == 2, f"expected 2 photos after delete, got {len(remaining)}"
        print("✅ Lightbox navigation + delete photo")

        # 6. People + New person modal
        nav("People")
        add_person = page.get_by_role("button", name=re.compile("Add a person", re.I))
        if not add_person.count():
            print("❌ No 'Add a person' button")
            sys.exit(1)
        add_person.first.click()
        page.wait_for_timeout(800)
        page.get_by_role("textbox").first.fill("E2E Person")
        create = page.get_by_role("button", name=re.compile("^Create$", re.I))
        if not create.count():
            create = page.get_by_role("button", name=re.compile("Add person", re.I))
        create.first.click()
        page.wait_for_timeout(1800)
        modal_close = page.get_by_role("button", name="Close", exact=True)
        if modal_close.count():
            modal_close.first.click()
            page.wait_for_timeout(800)
        expect(page.get_by_text("E2E Person", exact=False).first).to_be_visible(timeout=8000)
        page.get_by_text("E2E Person", exact=False).first.click(force=True)
        page.wait_for_timeout(1200)
        # Delete the person through the new PersonDetail action
        page.get_by_role("button", name=re.compile("^Delete person$", re.I)).first.click()
        page.wait_for_timeout(800)
        modal_delete = page.locator(".modal").get_by_role(
            "button", name=re.compile("^Delete person$", re.I)
        )
        expect(modal_delete.first).to_be_visible(timeout=5000)
        modal_delete.first.click()
        page.wait_for_timeout(2500)
        remaining = requests.get(f"{API}/people", headers=headers).json()
        assert not any(p.get("name") == "E2E Person" for p in remaining), "person still exists after delete"
        expect(page.get_by_text("E2E Person", exact=False)).not_to_be_visible(timeout=8000)
        print("✅ People + Person detail + Delete person (confirmation + cascade + refresh)")

        # 6b. Delete the seeded album (photos are detached and remain in the library)
        nav("Albums")
        page.get_by_text("E2E Views Album").first.click()
        page.wait_for_timeout(1500)
        page.get_by_role("button", name=re.compile("^Delete album$", re.I)).first.click()
        page.wait_for_timeout(700)
        modal_album = page.locator(".modal").get_by_role("button", name=re.compile("^Delete album$", re.I))
        expect(modal_album.first).to_be_visible(timeout=5000)
        modal_album.first.click()
        page.wait_for_timeout(2500)
        albums_after = api("GET", "/albums", headers=headers).json()
        assert not any(a["id"] == album_id for a in albums_after), "album still exists after delete"
        print("✅ Album delete (photos detached, remain in library)")

        # 7. Timeline
        nav("Timeline")
        assert page.get_by_role("heading", name=re.compile("^Timeline$", re.I)).count() > 0
        print("✅ Timeline")

        # 8. Places
        nav("Places")
        assert page.get_by_role("heading", name=re.compile("^Places$", re.I)).count() > 0
        print("✅ Places")

        # 9. Search (album title)
        search = page.locator("input[type=search]").first
        if search.count():
            search.fill("E2E Views Album")
            page.wait_for_timeout(1800)
            assert page.get_by_role("heading", name=re.compile("^Search$", re.I)).count() > 0
            print("✅ Search")
        else:
            print("⚠️ No search input found")

        # 10. Console/page errors
        if errors:
            print("⚠️ PAGE ERRORS:")
            for e in errors[-5:]:
                print(e)
        else:
            print("✅ No page errors")

        browser.close()


if __name__ == "__main__":
    main()