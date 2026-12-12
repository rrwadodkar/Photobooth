"""E2E: people management, click-to-tag, lightbox viewer, person photo view."""
import os, sys, time, json, base64, urllib.request, urllib.error, re
from playwright.sync_api import sync_playwright

API = 'http://localhost:8080/api/v1'
FRONTEND = 'http://localhost:3000'
USER = 'e2euser'
PASS = 'Passw0rd!23'
results = []
def check(name, cond, extra=''):
    results.append((name, bool(cond)))
    print(f"  [{'PASS' if cond else 'FAIL'}] {name} {extra}")

def api(method, path, token=None, body=None):
    data = json.dumps(body).encode() if body is not None else None
    headers = {'Content-Type': 'application/json'}
    if token: headers['Authorization'] = 'Bearer ' + token
    r = urllib.request.Request(API + path, data=data, headers=headers, method=method)
    try:
        resp = urllib.request.urlopen(r, timeout=20)
        return resp.status, json.loads(resp.read() or b'null')
    except urllib.error.HTTPError as e:
        return e.code, json.loads(e.read() or b'null')

def login():
    s, lr = api('POST', '/auth/login', body={"username": USER, "password": PASS})
    assert s == 200, f"login failed {s} {lr}"
    return lr['token']

def make_album_with_photos(token, n=3):
    s, alb = api('POST', '/albums', token, {"title": f"E2E {int(time.time())}"})
    assert s in (200, 201), f"create album {s} {alb}"
    aid = alb['id']
    png = base64.b64decode('iVBORw0KGgoAAAANSUhEUgAAAAoAAAAKCAYAAACNMs+9AAAALUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==')
    ids = []
    for i in range(n):
        b = '----E2E'
        body = (f'--{b}\r\nContent-Disposition: form-data; name="file"; filename="p{i}.png"\r\nContent-Type: image/png\r\n\r\n').encode() + png + f'\r\n--{b}--\r\n'.encode()
        r = urllib.request.Request(f'{API}/albums/{aid}/photos', data=body, method='POST',
            headers={'Authorization': 'Bearer ' + token, 'Content-Type': f'multipart/form-data; boundary={b}'})
        ids.append(json.loads(urllib.request.urlopen(r, timeout=20).read())['id'])
    return aid, ids

def main():
    token = login()
    aid, pids = make_album_with_photos(token)
    print(f"Setup: album={aid[:8]} photos={len(pids)}")

    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True)
        ctx = browser.new_context(viewport={'width': 1400, 'height': 900})
        page = ctx.new_page()
        errors = []
        page.on('pageerror', lambda e: errors.append('pageerror: ' + str(e)))

        # Login
        page.goto(FRONTEND, wait_until='networkidle')
        page.fill('input[placeholder="Username"]', USER)
        page.fill('input[placeholder="Password"]', PASS)
        page.get_by_role('button', name='Sign In').click()
        page.wait_for_selector('text=Albums', timeout=10000)
        check("Logged in and gallery loads", page.locator('text=Albums').first.is_visible())

        # People tab
        page.get_by_role('button', name=re.compile(r'^People$', re.I)).first.click()
        page.wait_for_timeout(1500)
        check("People directory visible", page.get_by_placeholder('Add a person').is_visible())
        # Add person Alice
        page.get_by_placeholder('Add a person').fill('Alice')
        page.get_by_role('button', name=re.compile(r'^Add$', re.I)).first.click()
        page.wait_for_timeout(1200)
        check("Person Alice added", page.get_by_text('Alice').first.is_visible())
        # Add person Bob
        page.get_by_placeholder('Add a person').fill('Bob')
        page.get_by_role('button', name=re.compile(r'^Add$', re.I)).first.click()
        page.wait_for_timeout(1200)
        check("Person Bob added", page.get_by_text('Bob').first.is_visible())

        # Gallery -> open lightbox on first photo -> tag Alice
        page.get_by_role('button', name=re.compile(r'^Gallery$', re.I)).first.click()
        page.wait_for_timeout(2500)
        thumbs = page.locator('img[src*="/photos/"]')
        check("Gallery thumbnails rendered", thumbs.count() > 0, f"count={thumbs.count()}")
        if thumbs.count() > 0:
            thumbs.first.click()
            page.wait_for_timeout(1500)
            check("Lightbox opened with tag mode", page.get_by_text('Tag people').first.is_visible() or page.get_by_text('Prev').first.is_visible())
            # enter tagging
            page.get_by_role('button', name=re.compile(r'Tag people', re.I)).first.click()
            page.wait_for_timeout(400)
            img = page.locator('img[alt="photo"]').first
            box = img.bounding_box()
            check("Image present in lightbox", box is not None)
            if box:
                # click at 30%,30% to place a tag (click -> default box)
                page.mouse.click(box['x'] + box['width'] * 0.3, box['y'] + box['height'] * 0.35)
                page.wait_for_timeout(1500)
                check("Person picker appeared", page.get_by_text('Tag who?').first.is_visible())
                # select Alice
                alice_btns = page.get_by_role('button', name=re.compile(r'^Alice$', re.I))
                if alice_btns.count():
                    alice_btns.first.click()
                    page.wait_for_timeout(1800)
                    check("Alice tagged on photo", page.get_by_text('Alice').first.is_visible())
                else:
                    check("Person picker lists Alice", False, "no Alice button in picker")
            # close
            page.get_by_role('button', name=re.compile(r'Close', re.I)).first.click()
            page.wait_for_timeout(800)

        # People -> Alice -> should show the tagged photo
        page.get_by_role('button', name=re.compile(r'^People$', re.I)).first.click()
        page.wait_for_timeout(1500)
        alice_rows = page.get_by_role('button', name=re.compile(r'^Alice$', re.I))
        check("Alice present in directory", alice_rows.count() > 0)
        if alice_rows.count():
            alice_rows.first.click()
            page.wait_for_timeout(2500)
            imgs = page.locator('img[src*="/photos/"]')
            check("Alice's photos view shows tagged photo", imgs.count() > 0, f"imgs={imgs.count()}")

        check("No page errors", len(errors) == 0, str(errors[:3]) if errors else '')
        browser.close()

    passed = sum(1 for _, c in results if c)
    print(f"\n=== {passed}/{len(results)} checks passed ===")
    failed = [n for n, c in results if not c]
    if failed:
        print("FAILED:", failed)
        return 1
    return 0

if __name__ == '__main__':
    sys.exit(main())
