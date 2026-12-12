import os
import re
import shutil
import sys
import tempfile
import uuid

import requests
from playwright.sync_api import sync_playwright

API = "http://localhost:8080/api/v1"
FRONTEND = os.environ.get("FRONTEND_URL", "http://localhost:3000")
IMG_DIR = r"C:/code/Photobooth/.testimg"


def api(method, path, **kwargs):
    return requests.request(method, f"{API}{path}", timeout=30, **kwargs)


def main():
    username = f"e2e_folder_{uuid.uuid4().hex[:6]}"
    password = "E2eFull123!"

    r = api("POST", "/auth/register", json={"username": username, "email": f"{username}@example.com", "password": password})
    if r.status_code not in (200, 201):
        print("register failed:", r.status_code, r.text[:200])
        sys.exit(1)
    r = api("POST", "/auth/login", json={"username": username, "password": password})
    if r.status_code != 200:
        print("login failed:", r.status_code, r.text[:200])
        sys.exit(1)
    token = r.json()["token"]
    headers = {"Authorization": f"Bearer {token}"}

    tmpdir = tempfile.mkdtemp(prefix="photobooth-folder-")
    shutil.copy(os.path.join(IMG_DIR, "lena.jpg"), os.path.join(tmpdir, "lena.jpg"))

    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True)
        page = browser.new_page()
        errors = []
        page.on("pageerror", lambda err: errors.append(str(err)))

        page.goto(FRONTEND)
        page.evaluate("t => localStorage.setItem('photobooth_token', t)", token)
        page.reload(wait_until="domcontentloaded")
        page.wait_for_selector(".brand", state="visible")
        page.wait_for_timeout(1500)

        # Home -> Import folder -> OS folder picker. The app auto-opens the
        # directory input after the modal opens.
        with page.expect_file_chooser() as fc_info:
            page.get_by_role("button", name=re.compile("Import folder")).first.click()
        chooser = fc_info.value
        chooser.set_files([tmpdir])

        # Wait for the folder to be processed and the upload button enabled.
        page.wait_for_function(
            "() => [...document.querySelectorAll('button')]"
            ".some(b => /Upload 1 photo/.test(b.textContent) && !b.disabled)",
            timeout=20000,
        )
        page.get_by_role("button", name=re.compile("Upload 1 photo")).first.click()

        page.get_by_text("Photos added to your library", exact=False).first.wait_for(state="visible", timeout=30000)
        page.wait_for_timeout(1000)

        albums = api("GET", "/albums", headers=headers).json()
        target = None
        for album in sorted(albums, key=lambda a: a.get("created_at", ""), reverse=True):
            photos = api("GET", f"/albums/{album['id']}/photos", headers=headers).json()
            if len(photos) == 1:
                faces = api("GET", f"/photos/{photos[0]['id']}/detected-faces", headers=headers).json()
                if len(faces) > 0:
                    target = (album, photos, faces)
                    break

        assert target, "folder import did not create an album with a photo and detected face"
        album, photos, faces = target
        print(f"✅ Folder import: {album['title']!r} | {len(photos)} photo | {len(faces)} detected face(s)")
        assert not errors, errors
        print("✅ No page errors")
        browser.close()
        shutil.rmtree(tmpdir, ignore_errors=True)


if __name__ == "__main__":
    main()