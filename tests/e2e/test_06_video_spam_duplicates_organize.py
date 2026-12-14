"""E2E tests: Video upload & Lightbox playback, Smart Spam album, Duplicate check, and Auto-Organize (Place & Timeline Months)."""
from __future__ import annotations

import re
import shutil
import subprocess
import tempfile
from pathlib import Path

import pytest
import requests
from playwright.sync_api import Page, expect


def _make_sample_mp4(dest: Path) -> bool:
    """Create a tiny valid H.264 MP4 playable in Chromium (via local ffmpeg or openphoto_api container)."""
    ffmpeg = shutil.which("ffmpeg")
    if ffmpeg:
        res = subprocess.run(
            [
                ffmpeg, "-y", "-f", "lavfi", "-i", "color=c=teal:s=320x240:d=2",
                "-pix_fmt", "yuv420p", "-movflags", "+faststart", str(dest),
            ],
            capture_output=True,
        )
        return res.returncode == 0 and dest.exists()

    # Fallback: use ffmpeg inside running openphoto_api container when testing Docker stack
    res1 = subprocess.run(
        [
            "docker", "exec", "openphoto_api", "ffmpeg",
            "-y", "-f", "lavfi", "-i", "color=c=teal:s=320x240:d=2",
            "-pix_fmt", "yuv420p", "-movflags", "+faststart", "/tmp/e2e_clip.mp4",
        ],
        capture_output=True,
    )
    if res1.returncode != 0:
        return False
    res2 = subprocess.run(["docker", "cp", "openphoto_api:/tmp/e2e_clip.mp4", str(dest)], capture_output=True)
    subprocess.run(["docker", "exec", "openphoto_api", "rm", "-f", "/tmp/e2e_clip.mp4"], capture_output=True)
    return res2.returncode == 0 and dest.exists()


def test_video_spam_duplicates_and_auto_organize(
    authed_page: tuple[Page, dict[str, str]],
    app_stack: dict[str, str],
    test_media: dict[str, Path],
) -> None:
    page, user = authed_page
    api_base = app_stack["api_base"]
    headers = {"Authorization": f"Bearer {user['token']}"}

    # 1. Seed a clean inbox album via API, upload a valid screenshot + place/date photo via API,
    #    and upload a real MP4 video via UploadModal in the browser.
    alb_resp = requests.post(
        f"{api_base}/albums",
        json={"title": "Organize Inbox", "description": "Staging album"},
        headers=headers,
        timeout=15,
    )
    assert alb_resp.status_code in (200, 201), alb_resp.text
    inbox_id = alb_resp.json()["id"]

    # Photo with user-supplied Place + TakenAt for Place / Timeline Month organize tests:
    shot_bytes = test_media["lena_1"].read_bytes()
    up_place = requests.post(
        f"{api_base}/albums/{inbox_id}/photos",
        files={"file": ("paris_trip.jpg", shot_bytes, "image/jpeg")},
        headers=headers,
        timeout=20,
    )
    assert up_place.status_code in (200, 201), up_place.text
    place_photo_id = up_place.json()["id"]
    pr = requests.patch(
        f"{api_base}/photos/{place_photo_id}",
        json={
            "title": "Eiffel Afternoon",
            "place": "Paris, France",
            "taken_at": "2026-12-10T10:00:00Z",
        },
        headers=headers,
        timeout=15,
    )
    assert pr.status_code == 200, pr.text

    # Screenshot PNG (must be caught by Spam classifier)
    png_bytes = (
        b"\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x10\x00\x00\x00\x10"
        b"\x08\x02\x00\x00\x00\x90\x91h6\x00\x00\x00\x19IDATx\x9cc\xfc\xcf\xc0\xc0\xc0\xc0\xc4\xc0\xc0\x00\x00\x05\x00\x01\x01\x01\x94\x0f\x81\xb5\x00\x00\x00\x00IEND\xaeB`\x82"
    )
    up_shot = requests.post(
        f"{api_base}/albums/{inbox_id}/photos",
        files={"file": ("Screenshot_20261214.png", png_bytes, "image/png")},
        headers=headers,
        timeout=20,
    )
    assert up_shot.status_code in (200, 201), up_shot.text

    page.reload(wait_until="domcontentloaded")
    page.wait_for_selector(".brand", state="visible", timeout=15000)

    # 2. Upload MP4 video through UploadModal and verify Lightbox HTML5 <video> playback
    with tempfile.TemporaryDirectory() as td:
        mp4_path = Path(td) / "e2e_sample_video.mp4"
        if not _make_sample_mp4(mp4_path):
            pytest.skip("ffmpeg unavailable to synthesize sample MP4")

        page.locator("nav.nav").get_by_role("button", name=re.compile("^Albums")).click()
        page.locator(".album-card", has_text="Organize Inbox").first.click()
        expect(page.locator(".moment")).to_have_count(2, timeout=10000)

        page.get_by_role("button", name=re.compile("Add photos", re.I)).click()
        dialog = page.get_by_role("dialog")
        expect(dialog).to_be_visible()
        dialog.locator(".dropzone input[type='file']").set_input_files(str(mp4_path))
        expect(dialog.get_by_text("VIDEO", exact=True)).to_be_visible(timeout=5000)
        dialog.get_by_role("button", name=re.compile("^Upload 1 photo", re.I)).click()
        expect(dialog).to_be_hidden(timeout=20000)

        expect(page.locator(".moment")).to_have_count(3, timeout=10000)
        video_tile = page.locator(".moment", has=page.locator(".moment__video-badge")).first
        expect(video_tile).to_be_visible(timeout=8000)
        video_tile.click()

        viewer = page.locator(".viewer")
        expect(viewer).to_be_visible(timeout=8000)
        video_el = viewer.locator("video.viewer__img")
        expect(video_el).to_be_visible(timeout=10000)
        expect(viewer.locator("#viewer-edit-photo-btn")).to_have_count(0)
        page.wait_for_function(
            "() => { const v = document.querySelector('video.viewer__img'); return Boolean(v && !v.error && v.readyState >= 1); }",
            timeout=15000,
        )
        page.keyboard.press("Escape")
        expect(viewer).to_be_hidden()

    # 3. Smart Spam Album: scan -> verify Screenshot flagged (and video kept out) -> Not spam
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Albums")).click()
    spam_banner = page.get_by_role("region", name="Smart Spam Album")
    expect(spam_banner).to_be_visible(timeout=8000)
    spam_banner.get_by_role("button", name=re.compile("Scan images for spam", re.I)).click()

    expect(page.get_by_role("heading", name="Spam", exact=True)).to_be_visible(timeout=10000)
    expect(page.locator(".moment__spam-badge", has_text="Screenshot")).to_be_visible(timeout=8000)
    # MP4 video must NOT be classified as spam
    expect(page.locator(".moment__video-badge")).to_have_count(0)

    page.get_by_role("button", name="Select", exact=True).click()
    page.locator(".moment").first.click()
    page.get_by_role("button", name=re.compile("Not spam", re.I)).click()
    expect(page.get_by_text("No spam images found", exact=False)).to_be_visible(timeout=8000)

    # 4. Settings -> Duplicate Check & Auto-Organize by Place and Timeline (Months)
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Settings")).click()
    dup_btn = page.locator("#settings-duplicate-scan-btn")
    expect(dup_btn).to_be_visible(timeout=8000)
    dup_btn.click()
    dup_section = page.get_by_role("region", name="Duplicate check")
    expect(dup_section.get_by_text("0 duplicate copies found", exact=False)).to_be_visible(timeout=10000)

    org_section = page.get_by_role("region", name="Auto-organize albums")
    expect(org_section).to_be_visible()
    org_section.locator("#organize-source-album").select_option(inbox_id)

    # 4a. By Place -> preview then apply -> creates "Paris, France" album and migrates Eiffel Afternoon
    org_section.get_by_role("button", name="By Place", exact=True).click()
    org_section.locator("#settings-organize-preview-btn").click()
    expect(org_section.get_by_text("Paris, France (1)", exact=False)).to_be_visible(timeout=10000)
    org_section.locator("#settings-organize-run-btn").click()
    expect(org_section.get_by_text("Completed: 1 new album(s) created", exact=False)).to_be_visible(timeout=10000)

    # Verify newly created "Paris, France" album exists in Albums and holds Eiffel Afternoon
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Albums")).click()
    paris_card = page.locator(".album-card", has_text="Paris, France").first
    expect(paris_card).to_be_visible(timeout=8000)
    paris_card.click()
    expect(page.locator(".moment", has_text="Eiffel Afternoon")).to_be_visible(timeout=8000)

    # 4b. Timeline (Months) -> organize "Paris, France" into "December 2026"
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Settings")).click()
    org_section.get_by_role("button", name="Timeline (Months)", exact=True).click()
    # Leave source scope on "All library albums" so remaining items organize cleanly into month albums
    org_section.locator("#organize-source-album").select_option("")
    org_section.locator("#settings-organize-run-btn").click()
    expect(org_section.locator(".chip", has_text="December 2026 (3)").first).to_be_visible(timeout=10000)

    # 5. Trips -> set date range -> preview -> create trip album -> open album
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Trips")).click()
    expect(page.get_by_role("heading", name="Trips", exact=True)).to_be_visible(timeout=8000)
    page.locator("#trip-title-input").fill("Winter Paris Getaway")
    page.locator("#trip-start-date").fill("2026-12-09")
    page.locator("#trip-end-date").fill("2026-12-11")
    page.locator("#trip-preview-btn").click()
    expect(page.get_by_text("1 matching item(s) found", exact=False)).to_be_visible(timeout=8000)
    page.locator("#trip-create-btn").click()
    trip_card = page.locator("article.album-card", has_text="Winter Paris Getaway").first
    expect(trip_card).to_be_visible(timeout=10000)
    expect(trip_card).to_contain_text("1 item")
    trip_card.get_by_role("button", name="Open album", exact=True).click()
    expect(page.locator(".moment", has_text="Eiffel Afternoon")).to_be_visible(timeout=8000)
