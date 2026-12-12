import os
import re
import uuid

import requests
from playwright.sync_api import sync_playwright

API = "http://localhost:8080/api/v1"
FRONTEND = "http://localhost:5173"
IMG_DIR = r"C:/code/Photobooth/.testimg"


def api(method, path, **kwargs):
    return requests.request(method, f"{API}{path}", timeout=30, **kwargs)


def main():
    username = f"views_{uuid.uuid4().hex[:6]}"
    email = f"{username}@example.com"
    password = "ViewsTest123!"
    api("POST", "/auth/register", json={"username": username, "email": email, "password": password})
    r = api("POST", "/auth/login", json={"username": username, "password": password})
    token = r.json()["token"]
    headers = {"Authorization": f"Bearer {token}"}
    album_id = api("POST", "/albums", json={"title": "Views Album"}, headers=headers).json()["id"]
    for fname in ["lena.jpg", "messi.jpg"]:
        with open(os.path.join(IMG_DIR, fname), "rb") as f:
            api("POST", f"/albums/{album_id}/photos", files={"file": (fname, f, "image/jpeg")}, headers=headers)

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
            print("BUTTONS:", page.evaluate("() => [...document.querySelectorAll('button,a')].map(e => (e.innerText || e.getAttribute('aria-label') || '').trim()).filter(Boolean).slice(0, 80)"))
            print("HEADINGS:", page.evaluate("() => [...document.querySelectorAll('h1,h2')].map(e => e.innerText.trim()).filter(Boolean).slice(0, 20)"))
            print("BODY:", page.inner_text("body")[:1000].replace("\n", " | "))

        def nav(name):
            page.locator("nav").get_by_role("button", name=re.compile(f"^{name}")).first.click()
            page.wait_for_timeout(1200)

        # People + New person modal
        nav("People")
        dump("PEOPLE")
        np = page.get_by_role("button", name=re.compile("New person", re.I))
        if np.count():
            np.first.click()
            page.wait_for_timeout(800)
            dump("NEW PERSON MODAL")
            tb = page.get_by_role("textbox")
            if tb.count():
                tb.first.fill("Test Person")
            sub = page.get_by_role("button", name=re.compile("^Create", re.I))
            if sub.count():
                sub.first.click()
                page.wait_for_timeout(1500)
                dump("AFTER NEW PERSON")
                person = page.get_by_text("Test Person").first
                if person.count():
                    person.click()
                    page.wait_for_timeout(1200)
                    dump("PERSON DETAIL")
        else:
            print("No 'New person' button found")

        # Timeline / Places
        nav("Timeline")
        dump("TIMELINE")
        nav("Places")
        dump("PLACES")

        # Search
        inp = page.locator("input[type=search]").first
        if inp.count():
            inp.fill("lena")
            page.wait_for_timeout(1800)
            dump("SEARCH lena")

        # New album modal
        nav("Albums")
        na = page.get_by_role("button", name=re.compile("^New album", re.I))
        if na.count():
            na.first.click()
            page.wait_for_timeout(800)
            dump("NEW ALBUM MODAL")
            tb = page.get_by_role("textbox")
            if tb.count():
                tb.first.fill("E2E Created Album")
            sub = page.get_by_role("button", name=re.compile("^Create", re.I))
            if sub.count():
                sub.first.click()
                page.wait_for_timeout(1500)
                dump("AFTER NEW ALBUM")

        # Lightbox controls
        page.get_by_text("Views Album").first.click()
        page.wait_for_timeout(1200)
        photo = page.get_by_role("button", name=re.compile("Open photo:"))
        if photo.count():
            photo.first.click()
            page.wait_for_timeout(1200)
            dump("LIGHTBOX")
            for name, pattern in [("Next", "^Next"), ("Previous", "^Previous"), ("Close", "^Close viewer$")]:
                btn = page.get_by_role("button", name=re.compile(pattern, re.I))
                if btn.count():
                    print(f"clicking {name}")
                    btn.first.click()
                    page.wait_for_timeout(500)
                    print(f"after {name} body:", page.inner_text("body")[:300].replace("\n", " | "))

        browser.close()


if __name__ == "__main__":
    main()