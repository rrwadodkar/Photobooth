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
    api("POST", "/auth/register", json={"username": username, "email": email, "password": password})
    r = api("POST", "/auth/login", json={"username": username, "password": password})
    return r.json()["token"]


def main():
    token = auth()
    headers = {"Authorization": f"Bearer {token}"}
    r = api("POST", "/albums", json={"title": "Explore Album"}, headers=headers)
    album_id = r.json()["id"]
    for fname, mimetype in [("lena.jpg", "image/jpeg"), ("messi.jpg", "image/jpeg")]:
        with open(os.path.join(IMG_DIR, fname), "rb") as f:
            api("POST", f"/albums/{album_id}/photos", files={"file": (fname, f, mimetype)}, headers=headers)

    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True)
        page = browser.new_page()
        page.goto(FRONTEND)
        page.evaluate("t => localStorage.setItem('photobooth_token', t)", token)
        page.reload(wait_until="domcontentloaded")
        page.wait_for_selector(".brand", state="visible")
        page.wait_for_timeout(2000)

        def dump(label):
            print(f"\n===== {label} =====")
            buttons = page.evaluate(
                "() => [...document.querySelectorAll('button,a')].map(e => (e.innerText || e.getAttribute('aria-label') || '').trim()).filter(Boolean).slice(0, 80)"
            )
            print("BUTTONS:", buttons)
            print("HEADINGS:", page.evaluate("() => [...document.querySelectorAll('h1,h2')].map(e => e.innerText.trim()).filter(Boolean).slice(0, 20)"))
            print("BODY:", page.inner_text("body")[:900].replace("\n", " | "))

        def nav(name):
            page.locator("nav").get_by_role("button", name=re.compile(f"^{name}")).first.click()
            page.wait_for_timeout(1200)

        # Home
        dump("HOME")

        # Albums -> open album -> upload -> close -> open photo
        nav("Albums")
        dump("ALBUMS")
        page.get_by_text("Explore Album").first.click()
        page.wait_for_timeout(1200)
        dump("ALBUM DETAIL")

        # Upload flow
        page.get_by_role("button", name=re.compile("^Add photos", re.I)).first.click()
        page.wait_for_timeout(1000)
        dump("UPLOAD MODAL")
        inputs = page.locator('input[type="file"]')
        if inputs.count():
            inputs.first.set_input_files([os.path.join(IMG_DIR, "lena.jpg")])
            page.wait_for_timeout(1000)
        upload_btn = page.get_by_role("button", name=re.compile("^Upload \\d", re.I))
        if upload_btn.count():
            print("clicking upload button:", upload_btn.first.inner_text())
            upload_btn.first.click()
            page.wait_for_timeout(3000)
        dump("AFTER UPLOAD SUBMIT")
        # close modal if still open
        close_btn = page.get_by_role("button", name="Close", exact=True)
        if close_btn.count():
            close_btn.first.click()
            page.wait_for_timeout(800)

        # Open first photo
        imgs = page.locator("img")
        if imgs.count():
            try:
                imgs.first.click(force=True)
                page.wait_for_timeout(1200)
                dump("LIGHTBOX")
                for name in ["Next", "Previous", "Close"]:
                    btn = page.get_by_role("button", name=re.compile(f"^{name}", re.I))
                    if btn.count():
                        print("found control:", name, btn.count())
                # click Next if present
                nxt = page.get_by_role("button", name=re.compile("^Next", re.I))
                if nxt.count():
                    nxt.first.click()
                    page.wait_for_timeout(500)
                    print("clicked Next")
            except Exception as e:
                print("lightbox click failed:", e)

        # People
        nav("People")
        dump("PEOPLE")
        new_person = page.get_by_role("button", name=re.compile("New person", re.I))
        if new_person.count():
            new_person.first.click()
            page.wait_for_timeout(800)
            dump("NEW PERSON MODAL")
            name_input = page.get_by_role("textbox").first
            if name_input.count():
                name_input.fill("Test Person")
            submit = page.get_by_role("button", name=re.compile("Create", re.I))
            if submit.count():
                submit.first.click()
                page.wait_for_timeout(1500)
                dump("AFTER NEW PERSON")

        # Timeline
        nav("Timeline")
        dump("TIMELINE")

        # Places
        nav("Places")
        dump("PLACES")

        # Search
        inp = page.locator("input[type=search]").first
        if inp.count():
            inp.fill("lena")
            page.wait_for_timeout(1800)
            dump("SEARCH 'lena'")

        # New album modal
        nav("Albums")
        new_album = page.get_by_role("button", name=re.compile("^New album", re.I))
        if new_album.count():
            new_album.first.click()
            page.wait_for_timeout(800)
            dump("NEW ALBUM MODAL")
            textboxes = page.get_by_role("textbox")
            if textboxes.count():
                textboxes.first.fill("E2E Created Album")
            submit = page.get_by_role("button", name=re.compile("Create", re.I))
            if submit.count():
                submit.first.click()
                page.wait_for_timeout(1500)
                dump("AFTER NEW ALBUM")

        browser.close()


if __name__ == "__main__":
    main()