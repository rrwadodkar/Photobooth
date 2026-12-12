import os
import re
import uuid

import requests
from playwright.sync_api import sync_playwright

API = "http://localhost:8080/api/v1"
FRONTEND = "http://localhost:3000"
IMG_DIR = r"C:/code/Photobooth/.testimg"


def api(method, path, **kwargs):
    return requests.request(method, f"{API}{path}", timeout=30, **kwargs)


def auth():
    username = f"explore_{uuid.uuid4().hex[:6]}"
    email = f"{username}@example.com"
    password = "Explore123!"
    r = api("POST", "/auth/register", json={"username": username, "email": email, "password": password})
    print("register:", r.status_code)
    r = api("POST", "/auth/login", json={"username": username, "password": password})
    print("login:", r.status_code)
    return r.json()["token"]


def main():
    token = auth()
    headers = {"Authorization": f"Bearer {token}"}

    r = api("POST", "/albums", json={"title": "Explore Album"}, headers=headers)
    print("album:", r.status_code, r.text[:120])
    album_id = r.json()["id"]

    for fname, mimetype in [("lena.jpg", "image/jpeg"), ("messi.jpg", "image/jpeg")]:
        path = os.path.join(IMG_DIR, fname)
        if not os.path.exists(path):
            print("missing image", path)
            continue
        with open(path, "rb") as f:
            rr = api("POST", f"/albums/{album_id}/photos", files={"file": (fname, f, mimetype)}, headers=headers)
        print("upload", fname, rr.status_code)

    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True)
        page = browser.new_page()
        page.goto(FRONTEND)
        page.evaluate("t => localStorage.setItem('photobooth_token', t)", token)
        page.reload(wait_until="domcontentloaded")
        page.wait_for_selector(".brand", state="visible")
        page.wait_for_timeout(2500)

        def dump(label):
            print(f"\n===== {label} =====")
            buttons = page.evaluate(
                "() => [...document.querySelectorAll('button,a')].map(e => (e.innerText || e.getAttribute('aria-label') || '').trim()).filter(Boolean).slice(0, 80)"
            )
            print("BUTTONS:", buttons)
            print("HEADINGS:", page.evaluate("() => [...document.querySelectorAll('h1,h2')].map(e => e.innerText.trim()).filter(Boolean).slice(0, 20)"))
            print("BODY:", page.inner_text("body")[:1000].replace("\n", " | "))

        dump("HOME")

        # Albums
        page.locator("nav").get_by_role("button", name=re.compile("^Albums")).first.click()
        page.wait_for_timeout(1500)
        dump("ALBUMS")

        card = page.get_by_text("Explore Album").first
        if card.count():
            card.click()
            page.wait_for_timeout(1500)
            dump("ALBUM DETAIL")

            # Try to open upload via likely labels
            opened = False
            for label in ["Add Photos", "Upload Photos", "Upload", "Add photos"]:
                btn = page.get_by_role("button", name=label, exact=False)
                if btn.count():
                    btn.first.click()
                    page.wait_for_timeout(1200)
                    dump(f"UPLOAD via '{label}'")
                    inputs = page.locator('input[type="file"]')
                    if inputs.count():
                        inputs.first.set_input_files([os.path.join(IMG_DIR, "lena.jpg")])
                        page.wait_for_timeout(2500)
                        dump("AFTER UI UPLOAD")
                    opened = True
                    break
            if not opened:
                print("No upload button found; printing all buttons again above.")

            # Open the first photo in the album
            imgs = page.locator("img")
            if imgs.count():
                try:
                    imgs.first.click()
                    page.wait_for_timeout(1500)
                    dump("LIGHTBOX")
                    for name in ["Next", "Previous", "Close"]:
                        btn = page.get_by_role("button", name=name, exact=False)
                        if btn.count():
                            print("found control:", name, btn.count())
                except Exception as e:
                    print("lightbox click failed:", e)
            else:
                print("No images found on album detail")
        else:
            print("Album card not found")

        # People
        page.locator("nav").get_by_role("button", name=re.compile("^People")).first.click()
        page.wait_for_timeout(1500)
        dump("PEOPLE")

        # Timeline
        page.locator("nav").get_by_role("button", name=re.compile("^Timeline")).first.click()
        page.wait_for_timeout(1500)
        dump("TIMELINE")

        # Places
        page.locator("nav").get_by_role("button", name=re.compile("^Places")).first.click()
        page.wait_for_timeout(1500)
        dump("PLACES")

        # Search
        inp = page.locator("input[type=search]").first
        if inp.count():
            inp.fill("lena")
            page.wait_for_timeout(2000)
            dump("SEARCH 'lena'")
        else:
            print("No search input found")

        browser.close()


if __name__ == "__main__":
    main()