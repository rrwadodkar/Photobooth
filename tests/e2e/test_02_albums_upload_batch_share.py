"""E2E tests: Albums CRUD, UI upload & SHA-256 deduplication, batch actions/ZIP, ShareView, Delete album."""
from __future__ import annotations

import re
import zipfile
from pathlib import Path

from playwright.sync_api import Browser, Page, expect


def test_albums_upload_batch_share_and_delete(
    authed_page: tuple[Page, dict[str, str]],
    browser: Browser,
    test_media: dict[str, Path],
) -> None:
    page, _user = authed_page

    # 1. Navigate to Albums and create two albums via NewAlbumModal.
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Albums")).click()
    expect(page.get_by_role("heading", name="Albums", exact=True)).to_be_visible()

    def create_album_ui(title: str, desc: str) -> None:
        page.get_by_role("button", name=re.compile("New album", re.I)).first.click()
        modal = page.locator(".modal")
        expect(modal).to_be_visible()
        modal.locator("#new-album-title").fill(title)
        modal.locator("#new-album-description").fill(desc)
        modal.get_by_role("button", name="Create album", exact=True).click()
        expect(modal).to_be_hidden(timeout=10000)
        expect(page.get_by_text(title, exact=False).first).to_be_visible(timeout=8000)

    create_album_ui("Summer Trip", "Coastline highlights")
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Albums")).click()
    create_album_ui("Archive Vault", "Moved shots")
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Albums")).click()

    # 2. Open "Summer Trip" -> Edit album title & description -> verify persistence after reload.
    page.locator(".album-card", has_text="Summer Trip").first.click()
    expect(page.get_by_role("heading", name="Summer Trip")).to_be_visible(timeout=8000)

    page.get_by_role("button", name="Edit", exact=True).click()
    edit_modal = page.locator(".modal")
    edit_modal.locator("#edit-album-title").fill("Summer Trip Renamed")
    edit_modal.locator("#edit-album-desc").fill("Updated sunny memories")
    edit_modal.get_by_role("button", name="Save changes").click()
    expect(edit_modal).to_be_hidden(timeout=8000)
    expect(page.get_by_role("heading", name="Summer Trip Renamed")).to_be_visible()
    expect(page.locator(".sub")).to_contain_text("Updated sunny memories")

    # Reload and re-open album to confirm DB persistence.
    page.reload(wait_until="domcontentloaded")
    page.wait_for_selector(".brand", state="visible", timeout=15000)
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Albums")).click()
    page.locator(".album-card", has_text="Summer Trip Renamed").first.click()
    expect(page.get_by_role("heading", name="Summer Trip Renamed")).to_be_visible()

    # 3. Upload 3 unique photos via Add photos modal.
    page.get_by_role("button", name=re.compile("Add photos", re.I)).first.click()
    upload_modal = page.locator(".modal")
    expect(upload_modal).to_be_visible()
    upload_modal.locator('input[type="file"]').first.set_input_files(
        [str(test_media["lena_1"]), str(test_media["messi_1"]), str(test_media["gps_paris"])]
    )
    upload_btn = upload_modal.get_by_role("button", name=re.compile(r"^Upload\s+3", re.I))
    expect(upload_btn).to_be_visible(timeout=5000)
    upload_btn.click()
    expect(upload_modal).to_be_hidden(timeout=20000)

    expect(page.locator(".sub")).to_contain_text("3 photos", timeout=10000)
    expect(page.locator(".moment")).to_have_count(3, timeout=10000)

    # 4. Upload byte-identical duplicate (lena_dup) -> UploadModal reports duplicate skipped, count stays 3.
    page.get_by_role("button", name=re.compile("Add photos", re.I)).first.click()
    upload_modal = page.locator(".modal")
    upload_modal.locator('input[type="file"]').first.set_input_files([str(test_media["lena_dup"])])
    upload_modal.get_by_role("button", name=re.compile(r"^Upload\s+1", re.I)).click()
    expect(upload_modal).to_contain_text("duplicate", timeout=15000)
    upload_modal.get_by_role("button", name="Done", exact=True).or_(
        upload_modal.get_by_role("button", name="Close", exact=True)
    ).first.click()
    expect(page.locator(".moment")).to_have_count(3, timeout=8000)

    # 5. Batch Select -> Select all -> Favorite -> ZIP download -> Move 1 photo -> Trash 1 photo.
    page.get_by_role("button", name="Select", exact=True).click()
    batch_bar = page.locator(".batch-bar")
    expect(batch_bar).to_be_visible()

    batch_bar.get_by_role("button", name="Select all").click()
    expect(batch_bar).to_contain_text("3 selected")

    # Favorite all 3 in batch.
    batch_bar.get_by_role("button", name=re.compile("Favorite", re.I)).click()
    expect(page.locator(".moment__fav")).to_have_count(3, timeout=10000)

    # Select 2 and download ZIP.
    page.get_by_role("button", name="Select", exact=True).click()
    page.locator(".moment").nth(0).click()
    page.locator(".moment").nth(1).click()
    expect(page.locator(".batch-bar")).to_contain_text("2 selected")

    with page.expect_download(timeout=15000) as dl_info:
        page.locator(".batch-bar").get_by_role("button", name=re.compile("ZIP", re.I)).click()
    download = dl_info.value
    zip_path = download.path()
    assert zip_path is not None
    with zipfile.ZipFile(zip_path, "r") as zf:
        assert len(zf.namelist()) == 2, f"Expected 2 files in zip, got {zf.namelist()}"

    # Move 1 photo to "Archive Vault".
    page.locator(".moment").nth(1).click()  # unselect nth(1), leaving nth(0) selected
    expect(page.locator(".batch-bar")).to_contain_text("1 selected")
    page.locator('.batch-bar select[aria-label="Target album"]').select_option(label="Archive Vault")
    page.locator(".batch-bar").get_by_role("button", name="Move", exact=True).click()
    expect(page.locator(".moment")).to_have_count(2, timeout=10000)

    # 6. Public Album Share Link -> test in a completely unauthenticated incognito browser context!
    page.get_by_role("button", name=re.compile("Share", re.I)).click()
    share_modal = page.locator(".modal")
    share_input = share_modal.locator("input[readonly]")
    expect(share_input).to_be_visible(timeout=8000)
    share_url = share_input.input_value()
    assert "?share=" in share_url

    anon_ctx = browser.new_context(viewport={"width": 1280, "height": 800})
    anon_page = anon_ctx.new_page()
    try:
        anon_page.goto(share_url, wait_until="domcontentloaded")
        expect(anon_page.get_by_role("heading", name="Summer Trip Renamed")).to_be_visible(timeout=10000)
        expect(anon_page.locator(".moment")).to_have_count(2, timeout=8000)

        # Open shared lightbox viewer & navigate.
        anon_page.locator(".moment").first.click()
        expect(anon_page.locator(".viewer__counter")).to_have_text("1 / 2")
        anon_page.get_by_role("button", name="Next", exact=True).click()
        expect(anon_page.locator(".viewer__counter")).to_have_text("2 / 2")
        anon_page.get_by_role("button", name="Close", exact=True).click()
        expect(anon_page.locator(".viewer")).to_be_hidden()
    finally:
        anon_ctx.close()

    # Revoke link and verify incognito access shows Unavailable.
    share_modal.get_by_role("button", name="Revoke link").click()
    expect(share_modal).to_be_hidden(timeout=8000)

    anon_ctx2 = browser.new_context(viewport={"width": 1280, "height": 800})
    anon_page2 = anon_ctx2.new_page()
    try:
        anon_page2.goto(share_url, wait_until="domcontentloaded")
        expect(anon_page2.get_by_role("heading", name="Unavailable")).to_be_visible(timeout=8000)
    finally:
        anon_ctx2.close()

    # 7. Batch trash remaining photos or verify "Archive Vault" holds moved photo, then delete album.
    page.get_by_role("button", name=re.compile("Delete album", re.I)).click()
    del_modal = page.locator(".modal")
    del_modal.get_by_role("button", name=re.compile("Delete album", re.I)).click()
    expect(del_modal).to_be_hidden(timeout=10000)

    # Lands back on Albums list without "Summer Trip Renamed"; Archive Vault still has its 1 moved photo.
    expect(page.get_by_role("heading", name="Albums", exact=True)).to_be_visible()
    expect(page.locator(".album-card", has_text="Summer Trip Renamed")).to_have_count(0)
    page.locator(".album-card", has_text="Archive Vault").first.click()
    expect(page.locator(".moment")).to_have_count(1, timeout=8000)
