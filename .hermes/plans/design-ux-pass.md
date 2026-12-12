# Plan: Make Photobooth more user-friendly (design-system + UX/a11y pass)

Context: Photobooth = React SPA (frontend/src/App.jsx, 834 lines) + Go API + AI face detection.
Current UI: Tailwind CDN, ad-hoc gray/blue classes, placeholders-only inputs, sparse empty states.

## Research applied
- Accessibility/UX (W3C, Princeton, Fluent, designify): WCAG 2.2 AA — 4.5:1 text contrast, 3:1 large text/UI,
  visible :focus-visible focus rings, keyboard-operable, real <label> not just placeholder, 44px touch targets,
  don't rely on color alone (icon+text for errors/status), clear feedback, grouped headings/whitespace.
- Vercel web interface guidelines: keyboard works everywhere, match visual/hit targets (>=24px, 44px mobile),
  loading states with min duration, errors surfaced, URL/state where relevant, accessible names on icon buttons.
- Design system (Airbnb template): warm near-black #222222 text, Rausch Red #ff385c singular accent, DM Sans,
  generous radius (8 btn / 14 badge / 20 card / 50% controls), three-layer soft shadows, photography-first.

## Goals
1. Coherent warm design system (design.css) + apply across auth, nav, album cards, lightbox, people, states.
2. Accessibility: real labels, focus-visible rings, aria-live feedback, 44px targets, keyboard nav in lightbox.
3. UX: helpful empty states, loading skeletons, clearer primary actions, confirm-before-destructive, better lightbox.

## Steps
- [ ] Read full App.jsx (fidelity)
- [ ] Add src/design.css (tokens, base, components, a11y, states, responsive, reduced-motion)
- [ ] Wire design.css in index.html (keep Tailwind CDN for utilities, load design after)
- [ ] Redesign auth views (labels, hierarchy, feedback)
- [ ] Redesign dashboard nav + New Album + empty/loading states
- [ ] Redesign AlbumCard (photo-first grid, upload, counts, empty)
- [ ] Redesign Lightbox (keyboard nav, focus, clearer sidebar/controls, a11y)
- [ ] Redesign PeopleView / PersonPhotos (enroll guidance, empty, backfill)
- [ ] Rebuild, screenshot, run full automated suite (13/6/9/6/6) + fix regressions
