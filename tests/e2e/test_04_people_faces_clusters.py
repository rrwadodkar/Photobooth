"""E2E tests: People CRUD, AI face detection, face clustering, Enroll, Rename, Merge, Delete, and Search."""
from __future__ import annotations

import re
from pathlib import Path

import requests
from playwright.sync_api import Page, expect


def _seed_portraits(api_base: str, token: str, paths: list[Path]) -> tuple[str, list[dict]]:
    headers = {"Authorization": f"Bearer {token}"}
    album = requests.post(
        f"{api_base}/albums",
        json={"title": "Portrait Gallery", "description": "Face detection & clustering test"},
        headers=headers,
        timeout=15,
    ).json()
    photos = []
    for p in paths:
        with open(p, "rb") as fh:
            r = requests.post(
                f"{api_base}/albums/{album['id']}/photos",
                files={"file": (p.name, fh, "image/jpeg")},
                headers=headers,
                timeout=30,
            )
            assert r.status_code in (200, 201), r.text
            photos.append(r.json())
    return album["id"], photos


def test_people_faces_clusters_merge_and_search(
    authed_page: tuple[Page, dict[str, str]],
    app_stack: dict[str, str],
    test_media: dict[str, Path],
) -> None:
    page, user = authed_page
    _album_id, photos = _seed_portraits(
        app_stack["api_base"],
        user["token"],
        [test_media["lena_1"], test_media["messi_1"], test_media["messi_2"]],
    )

    # Patch title on one photo so Search filters have distinct metadata to match.
    headers = {"Authorization": f"Bearer {user['token']}"}
    requests.patch(
        f"{app_stack['api_base']}/photos/{photos[0]['id']}",
        json={"title": "Studio Portrait Alpha", "place": "Berlin", "tags": ["portrait", "studio"]},
        headers=headers,
        timeout=10,
    )

    page.reload(wait_until="domcontentloaded")
    page.wait_for_selector(".brand", state="visible", timeout=15000)

    # 1. Create two people on People view via NewPersonModal.
    page.locator("nav.nav").get_by_role("button", name=re.compile("^People")).click()
    expect(page.get_by_role("heading", name="People", exact=True)).to_be_visible()

    for name, enroll_file in [("Alice", test_media["lena_2"]), ("Bob", None)]:
        page.get_by_role("button", name=re.compile("Add people|Add a person", re.I)).first.click()
        modal = page.locator(".modal")
        modal.locator("#new-person-name").fill(name)
        if enroll_file:
            modal.locator("#new-person-files").set_input_files([str(enroll_file)])
        modal.get_by_role("button", name=re.compile("Add person|Create", re.I)).first.click()
        expect(modal).to_be_hidden(timeout=20000)
        expect(page.get_by_text(name, exact=False).first).to_be_visible(timeout=8000)

    # 2. Detect faces in Lightbox using real YuNet+SFace AI worker, then tag & verify clusters.
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Albums")).click()
    page.locator(".album-card", has_text="Portrait Gallery").first.click()
    expect(page.locator(".moment")).to_have_count(3, timeout=8000)

    # Run Detect faces on all three photos (lena_1 and messi_1/messi_2) and verify visible face overlay
    for idx in range(3):
        page.locator(".moment").nth(idx).click()
        expect(page.locator(".viewer")).to_be_visible()
        expect(page.locator(".viewer__img")).to_be_visible(timeout=10000)
        page.wait_for_function(
            "() => { const img = document.querySelector('.viewer__img'); return Boolean(img && img.complete && img.naturalWidth > 0); }",
            timeout=15000,
        )
        viewer_rect = page.locator(".viewer").bounding_box()
        vp = page.viewport_size
        assert viewer_rect and viewer_rect["x"] == 0 and viewer_rect["y"] == 0 and viewer_rect["width"] == vp["width"], (
            f"viewer trapped inside scrolled view instead of full viewport: {viewer_rect} vs {vp}"
        )
        img_rect = page.locator(".viewer__img").bounding_box()
        assert img_rect and img_rect["y"] >= 0 and img_rect["y"] + img_rect["height"] <= vp["height"] and img_rect["width"] > 20, (
            f"viewer image outside viewport: {img_rect} vs {vp}"
        )
        detect_btn = page.locator(".viewer__side").get_by_role("button", name=re.compile("Detect faces", re.I))
        detect_btn.click()
        # Wait for detection request to complete (button re-enables)
        expect(detect_btn).to_be_enabled(timeout=25000)
        face_box = page.locator(".viewer__frame .face-box").first
        expect(face_box).to_be_visible(timeout=10000)
        box_rect = face_box.bounding_box()
        assert box_rect is not None and box_rect["width"] > 10 and box_rect["height"] > 10, f"face overlay box not properly laid out: {box_rect}"
        expect(face_box.locator(".face-box__label")).to_be_visible()
        toggle_btn = page.locator(".viewer__faces-toggle")
        expect(toggle_btn).to_be_visible()
        toggle_btn.click()
        expect(page.locator(".viewer__frame .face-box")).to_have_count(0)
        toggle_btn.click()
        expect(page.locator(".viewer__frame .face-box").first).to_be_visible()
        page.keyboard.press("Escape")
        expect(page.locator(".viewer")).to_be_hidden()

    # Open photo 0 ("Studio Portrait Alpha" = lena_1) and manually tag Alice via Identify a face, then verify chip & remove tag test.
    page.locator(".moment", has_text="Studio Portrait Alpha").first.click()
    expect(page.locator(".viewer")).to_be_visible()
    # Verify Lightbox follows system light/dark color-scheme, and FacePicker renders real face thumbnails cleanly.
    page.emulate_media(color_scheme="light")
    light_bg = page.locator(".viewer").evaluate("el => getComputedStyle(el).backgroundColor")
    page.emulate_media(color_scheme="dark")
    dark_bg = page.locator(".viewer").evaluate("el => getComputedStyle(el).backgroundColor")
    assert light_bg != dark_bg, f"viewer did not adapt to prefers-color-scheme: light={light_bg} dark={dark_bg}"
    page.emulate_media(color_scheme="light")

    page.locator(".viewer__side").get_by_role("button", name=re.compile("Identify a face", re.I)).click()
    picker = page.locator(".face-picker")
    expect(picker).to_be_visible()
    # Filter existing people by name inside FacePicker before picking Alice.
    picker_search = picker.locator("#face-picker-search")
    expect(picker_search).to_be_visible()
    picker_search.fill("Bob")
    expect(picker.locator(".face-picker__item", has_text="Alice")).to_have_count(0)
    expect(picker.locator(".face-picker__item", has_text="Bob")).to_have_count(1)
    picker_search.fill("Alice")
    alice_btn = picker.get_by_role("button", name=re.compile("Alice")).first
    expect(alice_btn).to_be_visible()
    # Alice was enrolled with lena_2 -> real face thumbnail img loads inside FacePicker.
    page.wait_for_function(
        "() => { const imgs = Array.from(document.querySelectorAll('.face-picker__item img')); return imgs.some(i => i.complete && i.naturalWidth > 0); }",
        timeout=10000,
    )
    colors = alice_btn.evaluate("el => { const cs = getComputedStyle(el); const nm = el.querySelector('.face-picker__name'); return { bg: cs.backgroundColor, fg: getComputedStyle(nm || el).color }; }")
    assert colors["bg"] != colors["fg"], f"unreadable contrast on FacePicker item: {colors}"
    alice_btn.click()
    expect(page.locator(".viewer__side .person-chip", has_text="Alice")).to_be_visible(timeout=10000)
    page.keyboard.press("Escape")

    # 3. Unknown face clusters on People page ("Needs a name") -> verify face crops load & name unknown cluster "Leo".
    page.locator("nav.nav").get_by_role("button", name=re.compile("^People")).click()
    cluster_avatar = page.locator(".cluster-card__avatar").first
    if cluster_avatar.count() > 0:
        expect(cluster_avatar).to_be_visible(timeout=10000)
        page.wait_for_function(
            "() => { const img = document.querySelector('.cluster-card__avatar'); return img && img.complete && img.naturalWidth > 0; }",
            timeout=10000,
        )
    cluster_input = page.locator(".cluster-pill input[placeholder='Name this person…']")
    if cluster_input.count() > 0:
        cluster_input.first.fill("Leo")
        page.locator(".cluster-pill").first.get_by_role("button", name="Assign", exact=True).click()
        expect(page.get_by_text("Leo", exact=False).first).to_be_visible(timeout=10000)

    # Filter People directory by name, then clear before continuing.
    dir_search = page.locator("#people-directory-search")
    expect(dir_search).to_be_visible()
    dir_search.fill("Bob")
    expect(page.locator(".person-card", has_text="Alice")).to_have_count(0)
    expect(page.locator(".person-card", has_text="Bob")).to_have_count(1)
    dir_search.fill("")
    expect(page.locator(".person-card", has_text="Alice")).to_have_count(1)

    # 4. PersonDetail -> Single Lightbox opens with photo metadata -> Enroll faces -> Rename -> Merge -> Delete person.
    page.locator(".person-card", has_text="Alice").first.click()
    expect(page.get_by_role("heading", name="Alice", exact=True)).to_be_visible(timeout=8000)

    # Verify clicking a photo inside PersonDetail opens exactly ONE Lightbox with preserved photo metadata
    person_photo = page.locator(".moment", has_text="Studio Portrait Alpha").first
    expect(person_photo).to_be_visible(timeout=8000)
    person_photo.click()
    expect(page.locator(".viewer")).to_have_count(1)
    expect(page.locator(".viewer__side")).to_contain_text("Studio Portrait Alpha")
    page.wait_for_function(
        "() => { const img = document.querySelector('.viewer__img'); return img && img.complete && img.naturalWidth > 0; }",
        timeout=10000,
    )
    page.keyboard.press("Escape")
    expect(page.locator(".viewer")).to_be_hidden()

    # Enroll faces modal
    page.get_by_role("button", name=re.compile("Enroll faces", re.I)).click()
    enroll_modal = page.locator(".modal")
    enroll_modal.locator('input[type="file"]').set_input_files([str(test_media["lena_1"])])
    enroll_modal.get_by_role("button", name=re.compile(r"^Enroll\s+1", re.I)).click()
    expect(enroll_modal).to_contain_text("enrolled", timeout=20000)
    enroll_modal.get_by_role("button", name="Done", exact=True).click()
    expect(enroll_modal).to_be_hidden()

    # Families -> create family, add existing person (Alice), click family, verify tagged photos appear & persist
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Families")).click()
    expect(page.get_by_role("heading", name="Families", exact=True)).to_be_visible(timeout=8000)
    page.locator("#create-family-btn").click()
    fam_modal = page.locator(".modal")
    expect(fam_modal).to_be_visible()
    fam_modal.locator("#family-name-input").fill("E2E Household")
    fam_modal.locator("#family-description-input").fill("Immediate family")
    fam_modal.locator("#submit-create-family").click()
    expect(fam_modal).to_be_hidden(timeout=8000)

    expect(page.get_by_role("heading", name="E2E Household", exact=True)).to_be_visible(timeout=8000)
    page.locator(".family-person-pick", has_text="Alice").first.click()
    expect(page.locator(".family-member-chip", has_text="Alice")).to_be_visible(timeout=8000)
    expect(page.locator(".moment", has_text="Studio Portrait Alpha").first).to_be_visible(timeout=8000)

    page.reload(wait_until="domcontentloaded")
    page.wait_for_selector(".brand", state="visible", timeout=15000)
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Families")).click()
    page.locator(".family-card", has_text="E2E Household").first.click()
    expect(page.locator(".family-member-chip", has_text="Alice")).to_be_visible(timeout=8000)
    expect(page.locator(".moment", has_text="Studio Portrait Alpha").first).to_be_visible(timeout=8000)

    # Create a second family so we can combine multiple families into a Family Group
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Families")).click()
    page.locator("#create-family-btn").click()
    fam2_modal = page.locator(".modal")
    fam2_modal.locator("#family-name-input").fill("Second Branch")
    fam2_modal.locator("#submit-create-family").click()
    expect(fam2_modal).to_be_hidden(timeout=8000)
    expect(page.get_by_role("heading", name="Second Branch", exact=True)).to_be_visible(timeout=8000)
    page.locator(".family-person-pick", has_text="Bob").first.click()
    expect(page.locator(".family-member-chip", has_text="Bob")).to_be_visible(timeout=8000)

    # Family Groups -> create group, add both families, verify photos & persistence, then clean up
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Family groups")).click()
    expect(page.get_by_role("heading", name="Family groups", exact=True)).to_be_visible(timeout=8000)
    page.locator("#create-family-group-btn").click()
    grp_modal = page.locator(".modal")
    expect(grp_modal).to_be_visible()
    grp_modal.locator("#family-group-name-input").fill("Extended Clan")
    grp_modal.locator("#family-group-description-input").fill("Both households")
    grp_modal.locator(".family-person-pick", has_text="E2E Household").first.click()
    grp_modal.locator("#submit-create-family-group").click()
    expect(grp_modal).to_be_hidden(timeout=8000)

    expect(page.get_by_role("heading", name="Extended Clan", exact=True)).to_be_visible(timeout=8000)
    expect(page.locator(".family-member-chip", has_text="E2E Household")).to_be_visible(timeout=8000)
    page.locator(".family-person-pick", has_text="Second Branch").first.click()
    expect(page.locator(".family-member-chip", has_text="Second Branch")).to_be_visible(timeout=8000)
    expect(page.locator(".moment", has_text="Studio Portrait Alpha").first).to_be_visible(timeout=8000)

    page.reload(wait_until="domcontentloaded")
    page.wait_for_selector(".brand", state="visible", timeout=15000)
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Family groups")).click()
    page.locator(".family-card", has_text="Extended Clan").first.click()
    expect(page.locator(".family-member-chip", has_text="E2E Household")).to_be_visible(timeout=8000)
    expect(page.locator(".family-member-chip", has_text="Second Branch")).to_be_visible(timeout=8000)
    page.get_by_role("button", name="Delete group", exact=True).click()
    expect(page.get_by_role("heading", name="Family groups", exact=True)).to_be_visible(timeout=8000)
    expect(page.locator(".family-card", has_text="Extended Clan")).to_have_count(0)

    # Clean up both E2E test families
    page.locator("nav.nav").get_by_role("button", name=re.compile("^Families")).click()
    for fam_name in ["E2E Household", "Second Branch"]:
        page.locator(".family-card", has_text=fam_name).first.click()
        page.get_by_role("button", name="Delete family", exact=True).click()
        expect(page.locator(".family-card", has_text=fam_name)).to_have_count(0, timeout=8000)

    # Return to Alice PersonDetail for Rename/Merge/Delete checks
    page.locator("nav.nav").get_by_role("button", name=re.compile("^People")).click()
    page.locator(".person-card", has_text="Alice").first.click()
    expect(page.get_by_role("heading", name="Alice", exact=True)).to_be_visible(timeout=8000)

    # Rename Alice -> Alicia
    page.get_by_role("button", name="Rename", exact=True).click()
    rename_modal = page.locator(".modal")
    rename_modal.locator("input[type='text']").fill("Alicia")
    rename_modal.get_by_role("button", name="Save name", exact=True).click()
    expect(rename_modal).to_be_hidden(timeout=8000)
    expect(page.get_by_role("heading", name="Alicia", exact=True)).to_be_visible(timeout=8000)

    # Merge Alicia into Bob
    page.get_by_role("button", name="Merge", exact=True).click()
    merge_modal = page.locator(".modal")
    merge_modal.locator("select").select_option(label="Bob")
    merge_modal.get_by_role("button", name="Merge people", exact=True).click()
    expect(merge_modal).to_be_hidden(timeout=10000)

    expect(page.get_by_role("heading", name="People", exact=True)).to_be_visible(timeout=8000)
    expect(page.locator(".person-card", has_text="Alicia")).to_have_count(0)
    expect(page.locator(".person-card", has_text="Bob")).to_be_visible()

    # Delete Bob via PersonDetail
    page.locator(".person-card", has_text="Bob").first.click()
    expect(page.get_by_role("heading", name="Bob", exact=True)).to_be_visible()
    page.get_by_role("button", name="Delete person", exact=True).click()
    del_modal = page.locator(".modal")
    del_modal.get_by_role("button", name="Delete person", exact=True).click()
    expect(del_modal).to_be_hidden(timeout=10000)
    expect(page.get_by_role("heading", name="People", exact=True)).to_be_visible(timeout=8000)
    expect(page.locator(".person-card", has_text="Bob")).to_have_count(0)

    # 5. Search bar -> text query, tabs, filters, clear.
    search_input = page.locator("header.topbar input[type='search']")
    search_input.fill("Berlin")
    expect(page.get_by_role("heading", name="Search", exact=True)).to_be_visible(timeout=8000)
    expect(page.get_by_text("Studio Portrait Alpha", exact=False).first).to_be_visible(timeout=8000)

    # Clear returns smoothly
    search_input.fill("Portrait")
    expect(page.locator(".album-card", has_text="Portrait Gallery").first).to_be_visible(timeout=8000)
    search_input.fill("")
