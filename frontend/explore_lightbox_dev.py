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
    username = f"lbd_{uuid.uuid4().hex[:6]}"
    email = f"{username}@example.com"
    password = "LbTest123!"
    api("POST", "/auth/register", json={"username": username, "email": email, "password": password})
    r = api("POST", "/auth/login", json={"username": username, "password": password})
    token = r.json()["token"]
    headers = {"Authorization": f"Bearer {token}"}
    album_id = api("POST", "/albums", json={"title": "Lightbox Dev Album"}, headers=headers).json()["id"]
    for fname in ["lena.jpg", "messi.jpg"]:
        with open(os.path.join(IMG_DIR, fname), "rb") as f:
            api("POST", f"/albums/{album_id}/photos", files={"file": (fname, f, "image/jpeg")}, headers=headers)

    console_msgs = []
    page_errors = []

    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True)
        page = browser.new_page()
        page.on("console", lambda msg: console_msgs.append(f"{msg.type} @ {msg.location.get('scriptName')}:{msg.location.get('lineNumber')}: {msg.text}"))
        page.on("pageerror", lambda err: page_errors.append(err.stack or str(err)))

        page.goto(FRONTEND)
        page.evaluate("t => localStorage.setItem('photobooth_token', t)", token)
        page.reload(wait_until="domcontentloaded")
        page.wait_for_selector(".brand", state="visible")
        page.wait_for_timeout(2000)

        page.locator("nav").get_by_role("button", name=re.compile("^Albums")).first.click()
        page.wait_for_timeout(1200)
        page.get_by_text("Lightbox Dev Album").first.click()
        page.wait_for_timeout(1500)

        print("photo buttons:", page.get_by_role("button", name=re.compile("Open photo:")).count())
        page.get_by_role("button", name=re.compile("Open photo:")).first.click()
        page.wait_for_timeout(2500)

        print("body len:", len(page.inner_text("body")))
        print("body:", page.inner_text("body")[:1200].replace("\n", " | "))
        print("buttons:", page.evaluate("() => [...document.querySelectorAll('button')].map(e => (e.innerText || e.getAttribute('aria-label') || '').trim()).filter(Boolean).slice(0, 40)"))
        print("PAGE ERRORS:")
        for e in page_errors[-10:]:
            print(e)
            print("---")
        print("CONSOLE:")
        for c in console_msgs[-20:]:
            print(c)

        browser.close()


if __name__ == "__main__":
    main()