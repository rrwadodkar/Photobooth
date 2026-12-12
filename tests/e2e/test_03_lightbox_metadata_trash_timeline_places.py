"""E2E tests: Lightbox navigation, Favorites, Metadata editing, Trash/Restore/Empty, Timeline & Places."""
from __future__ import annotations

import re
from pathlib import Path

import requests
from playwright.sync_api import Page, expect


def _seed_album_and_photos(api_base: str, token: str, files: list[Path], title: str = "Places & Dates") -> str:
    headers = {"Authorization": f"Bearer {token}"}
    album_id = requests.post(
        f"{api_base}/albums",
        json={"title": title, "description": "EXIF GPS + capture dates"},
        headers=headers,
        timeout=15,
    ).json()["id"]
    for p in files:
        with open(p, "rb") as fh:
            r = requests.post(
                f"{api_base}/albums/{album_id}/photos",
                files={"file": (p.name, fh, "image/jpeg")},
                headers=headers,
                timeout=30,
            )
            assert r.status_code in (200, 201), f"seed upload {p.name} failed: {r.status_code} {r.text}"
    return album_id


def test_lightbox_metadata_trash_timeline_and_places(
    authed_page: tuple[Page, dict[str, str]],
    app_stack: dict[str, str],
    test_media: dict[str, Path],
) -> None:
    page, user = authed_page
    _seed_album_and_photos(
        app_stack["api_base"],
        user["token"],
        [test_media["lena_1"], test_media["gps_paris"], test_media["gps_tokyo"]],
    )

    page.reload(wait_until="domcontentloaded")
    page.wait_for_selector(".brand", state="visible", timeout=15000)

    # 1. Places view renders GPS map + location cards from EXIF GPS photos.
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Places")).click()
    expect(page.get_by_role("heading", name="Places", exact=True)).to_be_visible()
    expect(page.locator("svg[aria-label], .places-map, .album-card").first).to_be_visible(timeout=8000)
    expect(page.locator(".sub")).to_contain_text("2 photos with location data", timeout=8000)

    # Click a Place card to open its photos in Lightbox.
    page.locator(".album-card").first.click()
    expect(page.locator(".viewer")).to_be_visible(timeout=8000)
    expect(page.locator(".viewer__side")).to_contain_text("GPS")
    page.keyboard.press("Escape")
    expect(page.locator(".viewer")).to_be_hidden()

    # 2. Timeline view -> month grouping from EXIF DateTimeOriginal + Photos/Albums segmented toggle.
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Timeline")).click()
    expect(page.get_by_role("heading", name="Timeline", exact=True)).to_be_visible()
    expect(page.get_by_text("June 2025", exact=False)).to_be_visible(timeout=8000)
    expect(page.get_by_text("August 2025", exact=False)).to_be_visible(timeout=8000)

    page.get_by_role("group", name="Timeline view mode").get_by_role("button", name="Albums").click()
    expect(page.get_by_text("Places & Dates", exact=False).first).to_be_visible(timeout=8000)
    page.get_by_role("group", name="Timeline view mode").get_by_role("button", name="Photos").click()

    # 3. Home -> Open Lightbox -> Navigation (ArrowRight/ArrowLeft + buttons) -> Favorite -> Edit Metadata.
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Home")).click()
    worth_moments = page.get_by_role("region", name="Worth keeping").locator(".moment")
    expect(worth_moments.first).to_be_visible(timeout=8000)
    worth_moments.first.click()
    expect(page.locator(".viewer")).to_be_visible()
    expect(page.locator(".viewer__counter")).to_have_text("1 / 3")

    page.get_by_role("button", name="Next photo").click()
    expect(page.locator(".viewer__counter")).to_have_text("2 / 3")
    page.keyboard.press("ArrowRight")
    expect(page.locator(".viewer__counter")).to_have_text("3 / 3")
    page.keyboard.press("ArrowLeft")
    expect(page.locator(".viewer__counter")).to_have_text("2 / 3")

    # Favorite photo in Lightbox.
    fav_btn = page.locator(".viewer__like")
    fav_btn.click()
    expect(fav_btn).to_have_attribute("aria-pressed", "true", timeout=8000)
    expect(fav_btn).to_contain_text("Favorited")

    # Edit photo metadata in Lightbox sidebar.
    page.locator(".viewer__side").get_by_role("button", name="Edit", exact=True).click()
    page.locator('.viewer__side input[placeholder="Title"]').fill("Louvre Courtyard")
    page.locator('.viewer__side textarea[placeholder="Description"]').fill("Golden hour glass pyramid")
    page.locator('.viewer__side input[placeholder="Place"]').fill("Paris, France")
    page.locator('.viewer__side input[placeholder*="Tags"]').fill("architecture, paris, twilight")
    page.locator(".viewer__side").get_by_role("button", name="Save", exact=True).click()

    expect(page.locator(".viewer__side")).to_contain_text("Golden hour glass pyramid", timeout=8000)
    expect(page.locator(".viewer__side")).to_contain_text("Paris, France")
    expect(page.locator(".viewer__side")).to_contain_text("architecture")

    # Verify Favorites filter on Home after closing Lightbox.
    page.keyboard.press("Escape")
    expect(page.locator(".viewer")).to_be_hidden()

    page.get_by_role("group", name="Filter moments").get_by_role("button", name="Favorites").click()
    expect(worth_moments).to_have_count(1, timeout=8000)
    expect(worth_moments.first).to_contain_text("Louvre Courtyard")
    page.get_by_role("group", name="Filter moments").get_by_role("button", name="All").click()
    expect(worth_moments).to_have_count(3, timeout=8000)

    # 4. Soft-delete two photos -> Restore one from Trash modal -> Empty remaining trash.
    for _ in range(2):
        worth_moments.first.click()
        expect(page.locator(".viewer")).to_be_visible()
        page.locator(".viewer").get_by_role("button", name="Delete photo").click()
        del_modal = page.locator(".modal")
        del_modal.get_by_role("button", name="Move to trash").click()
        expect(page.locator(".viewer")).to_be_hidden(timeout=10000)

    expect(worth_moments).to_have_count(1, timeout=10000)

    page.get_by_role("button", name=re.compile(r"Trash", re.I)).first.click()
    trash_modal = page.locator(".modal")
    expect(trash_modal).to_contain_text("2 in trash", timeout=8000)

    # Restore first trashed photo -> count in Trash drops to 1, Home library returns to 2.
    trash_modal.get_by_role("button", name="Restore").first.click()
    expect(trash_modal).to_contain_text("1 in trash", timeout=8000)

    # Empty remaining trash.
    trash_modal.get_by_role("button", name="Empty trash").click()
    expect(trash_modal).to_contain_text("Your trash is empty.", timeout=8000)
    trash_modal.get_by_role("button", name="Close").first.click()
    expect(worth_moments).to_have_count(2, timeout=8000)

    # 5. Photoshop-style Photo Studio -> Filters, Text Layer, Crop UI, Brush, Save Copy & Overwrite.
    worth_moments.first.click()
    expect(page.locator(".viewer")).to_be_visible()
    page.locator("#viewer-edit-photo-btn").click()

    studio = page.locator(".studio")
    expect(studio).to_be_visible(timeout=8000)
    canvas = studio.locator(".studio__canvas")
    expect(canvas).to_be_visible(timeout=10000)
    page.wait_for_function(
        "() => { const c = document.querySelector('.studio__canvas'); return c && c.width > 10 && c.height > 10; }",
        timeout=10000,
    )

    # Apply preset filter + add Text layer + draw Brush stroke + verify Crop overlay
    studio.get_by_role("tab", name="Filters").click()
    studio.locator("[data-preset='vivid']").click()

    studio.locator("[data-tool='text']").click()
    studio.locator("#studio-add-text-btn").click()
    expect(studio.locator("#studio-text-input")).to_be_visible()
    studio.locator("#studio-text-input").fill("Studio 2026")
    expect(studio.get_by_role("tab", name=re.compile(r"Layers \(2\)"))).to_be_visible()

    studio.locator("[data-tool='crop']").click()
    expect(studio.locator(".studio__crop-box")).to_be_visible()

    studio.locator("[data-tool='brush']").click()
    box = canvas.bounding_box()
    assert box is not None
    page.mouse.move(box["x"] + box["width"] * 0.3, box["y"] + box["height"] * 0.3)
    page.mouse.down()
    page.mouse.move(box["x"] + box["width"] * 0.6, box["y"] + box["height"] * 0.4)
    page.mouse.up()

    # Save edited copy -> adds a new edited photo to the library
    studio.locator("#studio-save-copy").click()
    expect(studio).to_be_hidden(timeout=15000)
    page.keyboard.press("Escape")
    expect(page.locator(".viewer")).to_be_hidden()
    expect(worth_moments).to_have_count(3, timeout=10000)
    expect(page.locator(".moment", has_text="Edited").first).to_be_visible(timeout=8000)
