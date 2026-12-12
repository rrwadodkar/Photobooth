"""E2E tests: Multi-backend AI inference Settings page & Auto-generated MP4 Memory Videos."""
from __future__ import annotations

import re
from pathlib import Path

import requests
from playwright.sync_api import Page, expect


def _seed_memory_library(api_base: str, token: str, files: list[Path]) -> tuple[str, list[str]]:
    headers = {"Authorization": f"Bearer {token}"}
    album_id = requests.post(
        f"{api_base}/albums",
        json={"title": "Summer Highlights", "description": "Reels from this season"},
        headers=headers,
        timeout=15,
    ).json()["id"]
    photo_ids: list[str] = []
    for p in files:
        with open(p, "rb") as fh:
            r = requests.post(
                f"{api_base}/albums/{album_id}/photos",
                files={"file": (p.name, fh, "image/jpeg")},
                headers=headers,
                timeout=30,
            )
            assert r.status_code in (200, 201), r.text
            photo_ids.append(r.json()["id"])
    # Mark 2 photos as favorites so "Favorite Moments" suggestion appears too.
    for pid in photo_ids[:2]:
        rf = requests.post(f"{api_base}/photos/{pid}/favorite", headers=headers, timeout=10)
        assert rf.status_code == 200
    return album_id, photo_ids


def test_settings_ai_backends_and_memory_videos(
    authed_page: tuple[Page, dict[str, str]],
    app_stack: dict[str, str],
    mock_ai_server: dict,
    test_media: dict[str, Path],
) -> None:
    page, user = authed_page
    _album_id, _photo_ids = _seed_memory_library(
        app_stack["api_base"],
        user["token"],
        [test_media["lena_1"], test_media["messi_1"], test_media["gps_paris"]],
    )

    page.reload(wait_until="domcontentloaded")
    page.wait_for_selector(".brand", state="visible", timeout=15000)

    # =========================================================================
    # PART A: Settings — Multi-backend Local Vision Inference
    # =========================================================================
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Settings")).click()
    expect(page.get_by_role("heading", name="Settings", exact=True)).to_be_visible()
    expect(page.locator("#library-folder-input")).to_be_visible()

    # If mounted library folders are exposed (e.g. Docker /library), verify user folder selection & persistence.
    folder_chips = page.get_by_role("group", name="Available library folders").locator("button")
    if folder_chips.count() > 1:
        folder_chips.nth(1).click()
        chosen_folder = page.locator("#library-folder-input").input_value()
        page.get_by_role("button", name="Save folder", exact=True).click()
        expect(page.get_by_text("Library folder saved")).to_be_visible(timeout=8000)
        page.locator("nav.nav").get_by_role("button", name=re.compile("^Home")).click()
        expect(page.locator(".sub, p").filter(has_text="Active folder:").first).to_contain_text(chosen_folder, timeout=8000)
        page.locator("nav.nav").get_by_role("button", name=re.compile("^Settings")).click()
        expect(page.locator("#library-folder-input")).to_have_value(chosen_folder)

    # All 7 backend tiles are rendered
    for label in ["Ollama", "LM Studio", "llama.cpp", "vLLM", "LocalAI", "Custom OpenAI-Compatible", "Auto"]:
        expect(page.locator(".provider-tile", has_text=label).first).to_be_visible()

    # Select LM Studio -> verify defaults + localhost quick-swap helper
    page.locator(".provider-tile", has_text="LM Studio").first.click()
    expect(page.locator("#ai-base-url")).to_have_value("http://host.docker.internal:1234/v1")
    page.get_by_role("button", name="localhost", exact=True).click()
    expect(page.locator("#ai-base-url")).to_have_value("http://localhost:1234/v1")

    # Configure mock OpenAI server + Bearer token -> Test connection -> verify green Connected & model list
    mock_ai_server["handler"].expected_token = "e2e-secret-token"
    try:
        page.locator("#ai-base-url").fill(mock_ai_server["openai_url"])
        page.locator("#ai-api-key").fill("e2e-secret-token")
        page.locator("#ai-model").fill("auto")
        page.get_by_role("button", name="Test connection", exact=True).click()

        status_banner = page.locator("form.settings-card [role='status']")
        expect(status_banner).to_contain_text("Connected", timeout=10000)
        expect(status_banner).to_contain_text("mock-lmstudio-vision")
        # Model input auto-fills first discovered model when set to "auto"
        expect(page.locator("#ai-model")).to_have_value("mock-lmstudio-vision")

        # Toggle fallback providers & custom limits, then save settings
        page.get_by_role("button", name="Ollama", exact=True).click()
        page.locator("#ai-timeout").fill("120")
        page.locator("#ai-tokens").fill("512")
        tags_slider = page.locator("#ai-max-tags-limit")
        expect(tags_slider).to_be_visible()
        expect(tags_slider).to_have_attribute("min", "0")
        expect(tags_slider).to_have_attribute("max", "100")
        tags_slider.fill("30")
        page.get_by_role("button", name="Save settings", exact=True).click()
        expect(page.get_by_text("AI inference settings saved")).to_be_visible(timeout=8000)

        # Reload and re-open Settings -> confirm DB persistence & masked API key
        page.reload(wait_until="domcontentloaded")
        page.wait_for_selector(".brand", state="visible", timeout=15000)
        page.locator("nav.nav").get_by_role("button", name=re.compile("^Settings")).click()

        expect(page.locator(".provider-tile.is-selected")).to_contain_text("LM Studio", timeout=8000)
        expect(page.locator("#ai-base-url")).to_have_value(mock_ai_server["openai_url"])
        expect(page.locator("#ai-model")).to_have_value("mock-lmstudio-vision")
        expect(page.locator("#ai-timeout")).to_have_value("120")
        expect(page.locator("#ai-tokens")).to_have_value("512")
        expect(page.locator("#ai-max-tags-limit")).to_have_value("30")
        expect(page.get_by_role("button", name="Clear saved key")).to_be_visible()

        # Test clearing saved key
        page.get_by_role("button", name="Clear saved key").click()
        page.get_by_role("button", name="Save settings", exact=True).click()
        expect(page.get_by_text("AI inference settings saved")).to_be_visible(timeout=8000)
        page.reload(wait_until="domcontentloaded")
        page.locator("nav.nav").get_by_role("button", name=re.compile("^Settings")).click()
        expect(page.get_by_role("button", name="Clear saved key")).to_have_count(0)
    finally:
        mock_ai_server["handler"].expected_token = ""

    # =========================================================================
    # PART B: Memories — Auto-curated Suggestions & Rendered MP4 Video Playback
    # =========================================================================
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Memories")).click()
    expect(page.get_by_role("heading", name="Memories", exact=True)).to_be_visible()

    # Curated suggestion cards exist ("Recent Highlights", "Favorite Moments", album)
    expect(page.locator("#suggestions-title")).to_be_visible()
    expect(page.get_by_role("button", name="Generate", exact=True).first).to_be_visible(timeout=8000)

    # Create a custom highlight reel via Custom reel modal
    page.get_by_role("button", name=re.compile("Custom reel", re.I)).click()
    mv_modal = page.locator(".modal")
    mv_modal.locator("#mv-title").fill("E2E Cinematic Reel")
    mv_modal.locator("#mv-source").select_option("album")
    mv_modal.get_by_role("button", name="Cinematic", exact=True).click()
    mv_modal.locator("#mv-sec").fill("1.2")
    mv_modal.get_by_role("button", name="Generate video", exact=True).click()
    expect(mv_modal).to_be_hidden(timeout=10000)

    # Wait for real Python ai-worker + ffmpeg to complete rendering & polling to mount <video>
    reel_card = page.locator(".memory-video-card", has_text="E2E Cinematic Reel").first
    expect(reel_card).to_be_visible(timeout=8000)
    video_el = reel_card.locator("video")
    expect(video_el).to_be_visible(timeout=45000)

    # Verify video element actually loads valid 1280x720 H.264 stream
    video_info = video_el.evaluate(
        """(v) => new Promise((resolve, reject) => {
            if (v.readyState >= 1) {
                resolve({w: v.videoWidth, h: v.videoHeight, d: v.duration, src: v.currentSrc || v.src});
                return;
            }
            const timer = setTimeout(() => reject(new Error('video metadata timeout')), 15000);
            v.addEventListener('loadedmetadata', () => {
                clearTimeout(timer);
                resolve({w: v.videoWidth, h: v.videoHeight, d: v.duration, src: v.currentSrc || v.src});
            }, {once: true});
            v.addEventListener('error', () => {
                clearTimeout(timer);
                reject(new Error('video element error'));
            }, {once: true});
        })"""
    )
    assert video_info["w"] == 1280 and video_info["h"] == 720, f"Unexpected dimensions: {video_info}"
    assert video_info["d"] > 1.0, f"Unexpected duration: {video_info}"

    # Verify Download MP4 link works via API response check
    dl_href = reel_card.locator('a[aria-label="Download MP4"]').get_attribute("href")
    assert dl_href
    full_dl = dl_href if dl_href.startswith("http") else f"{app_stack['api_origin']}{dl_href}"
    vid_resp = requests.get(full_dl, timeout=15)
    assert vid_resp.status_code == 200
    assert "video/mp4" in vid_resp.headers.get("Content-Type", "")
    assert b"ftyp" in vid_resp.content[:128]

    # Trigger AlbumDetail "Make video" shortcut as well
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Albums")).click()
    page.locator(".album-card", has_text="Summer Highlights").first.click()
    page.get_by_role("button", name=re.compile("Make video", re.I)).click()
    expect(page.get_by_text("Memory video queued", exact=False)).to_be_visible(timeout=8000)

    # Return to Memories -> verify new card appears -> Delete custom reel -> stays gone on reload
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Memories")).click()
    expect(page.locator(".memory-video-card")).to_have_count(2, timeout=10000)
    reel_card = page.locator(".memory-video-card", has_text="E2E Cinematic Reel").first
    reel_card.locator('button[aria-label="Delete memory video"]').click()
    expect(page.locator(".memory-video-card", has_text="E2E Cinematic Reel")).to_have_count(0, timeout=8000)

    page.reload(wait_until="domcontentloaded")
    page.wait_for_selector(".brand", state="visible", timeout=15000)
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Memories")).click()
    expect(page.locator(".memory-video-card", has_text="E2E Cinematic Reel")).to_have_count(0)

    # Generate a video directly from the Prompt to Video textbox
    prompt_input = page.locator("#memory-prompt-input")
    expect(prompt_input).to_be_visible()
    prompt_input.fill("Upbeat reel of Summer Highlights")
    page.get_by_role("button", name="Generate from prompt", exact=True).click()
    prompt_card = page.locator(".memory-video-card", has_text="Upbeat reel of Summer Highlights").first
    expect(prompt_card).to_be_visible(timeout=8000)
    expect(prompt_card.locator("video")).to_be_visible(timeout=45000)

    # =========================================================================
    # PART C: Tags view in left navigation -> tag card -> photo grid + photo limit
    # =========================================================================
    headers = {"Authorization": f"Bearer {user['token']}"}
    photos = requests.get(f"{app_stack['api_base']}/photos", headers=headers, timeout=10).json()
    for p in photos[:2]:
        requests.patch(
            f"{app_stack['api_base']}/photos/{p['id']}",
            json={"tags": ["e2e_sunset", "vacation"]},
            headers=headers,
            timeout=10,
        )
    page.reload(wait_until="domcontentloaded")
    page.wait_for_selector(".brand", state="visible", timeout=15000)
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Tags")).click()
    expect(page.get_by_role("heading", name="Tags", exact=True)).to_be_visible()

    photo_limit_input = page.locator("#tag-photo-limit-input")
    expect(photo_limit_input).to_have_value("50")

    tag_card = page.locator(".tag-card", has_text="#e2e_sunset").first
    expect(tag_card).to_be_visible(timeout=10000)
    tag_card.click()
    expect(page.get_by_role("heading", name="#e2e_sunset", exact=True)).to_be_visible()
    if len(photos) >= 2:
        expect(page.locator(".moment")).to_have_count(2, timeout=8000)
        page.locator("#tag-photo-limit-input").fill("1")
        expect(page.locator(".moment")).to_have_count(1, timeout=5000)
        show_all_btn = page.get_by_role("button", name=re.compile(r"^Show all \(2\)$"))
        expect(show_all_btn).to_be_visible()
        show_all_btn.click()
        expect(page.locator(".moment")).to_have_count(2, timeout=5000)
    else:
        expect(page.locator(".moment").first).to_be_visible(timeout=8000)

    # Verify Tags slider limit = 1 and "# of photos in each tag" setting is visible and synced in Settings.
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Settings")).click()
    expect(page.locator("#settings-tag-photo-limit")).to_be_visible()
    if len(photos) >= 2:
        expect(page.locator("#settings-tag-photo-limit")).to_have_value("1")
    page.locator("#ai-max-tags-limit").fill("1")
    page.get_by_role("button", name="Save settings", exact=True).click()
    expect(page.get_by_text("AI inference settings saved")).to_be_visible(timeout=8000)
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Tags")).click()
    expect(page.locator(".tag-card")).to_have_count(1, timeout=8000)
    if len(photos) >= 2:
        expect(page.locator("#tag-photo-limit-input")).to_have_value("1")
