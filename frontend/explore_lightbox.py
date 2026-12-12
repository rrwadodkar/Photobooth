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


def main():
    username = f"lb_{uuid.uuid4().hex[:6]}"
    email = f"{username}@example.com"
    password = "LbTest123!"
    api("POST", "/auth/register", json={"username": username, "email": email, "password": password})
    r = api("POST", "/auth/login", json={"username": username, "password": password})
    token = r.json()["token"]
    headers = {"Authorization": f"Bearer {token}"}
    album_id = api("POST", "/albums", json={"title": "Lightbox Album"}, headers=headers).json()["id"]
    for fname in ["lena.jpg", "messi.jpg"]:
        with open(os.path.join(IMG_DIR, fname), "rb") as f:
            api("POST", f"/albums/{album_id}/photos", files={"file": (fname, f, "image/jpeg")}, headers=headers)

    console_errors = []
    page_errors = []

    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True)
        page = browser.new_page()
        page.on("console", lambda msg: console_errors.append(f"{msg.type}: {msg.text}") if msg.type == "error" else None)
        page.on("pageerror", lambda err: page_errors.append(str(err)))

        page.goto(FRONTEND)
        page.evaluate("t => localStorage.setItem('photobooth_token', t)", token)
        page.reload(wait_until="domcontentloaded")
        page.wait_for_selector(".brand", state="visible")
        page.wait_for_timeout(2000)

        page.locator("nav").get_by_role("button", name=re.compile("^Albums")).first.click()
        page.wait_for_timeout(1200)
        page.get_by_text("Lightbox Album").first.click()
        page.wait_for_timeout(1500)

        print("BEFORE CLICK body:", page.inner_text("body")[:400].replace("\n", " | "))
        print("photo buttons:", page.get_by_role("button", name=re.compile("Open photo:")).count())

        photo_btn = page.get_by_role("button", name=re.compile("Open photo:")).first
        photo_btn.click()
        page.wait_for_timeout(2500)

        print("\nAFTER CLICK body len:", len(page.inner_text("body")))
        print("AFTER CLICK body:", page.inner_text("body")[:1000].replace("\n", " | "))
        print("AFTER CLICK buttons:", page.evaluate("() => [...document.querySelectorAll('button')].map(e => (e.innerText || e.getAttribute('aria-label') || '').trim()).filter(Boolean).slice(0, 40)"))
        print("AFTER CLICK headings:", page.evaluate("() => [...document.querySelectorAll('h1,h2')].map(e => e.innerText.trim()).filter(Boolean).slice(0, 20)"))
        if console_errors:
            print("CONSOLE ERRORS:", console_errors[-10:])
        if page_errors:
            print("PAGE ERRORS:", page_errors[-10:])
        if len(page.inner_text("body")) < 50:
            print("PAGE CONTENT SNIPPET:", page.content()[:2000])

        # Try close if a modal exists
        close = page.get_by_role("button", name=re.compile("^Close$", re.I))
        if close.count():
            close.first.click()
            page.wait_for_timeout(500)
            print("closed modal; body len:", len(page.inner_text("body")))

        browser.close()


if __name__ == "__main__":
    main()