# Installable app (PWA)

Status: Built. PRD: [PRD.md](../PRD.md). Spec: [TECH_SPEC.md](../TECH_SPEC.md) section 4.3. Related: [app-shell.md](app-shell.md), [security.md](security.md), [theme.md](theme.md), [desktop-app.md](desktop-app.md).

## Purpose

The browser's "Install app" adds a dock or taskbar icon that opens the dashboard in its own
window. When the server is not running, the window shows a page that says to run
`scripts/start.sh`. The installed app uses the same persistent session cookie as the browser.

The PWA and the desktop app ([desktop-app.md](desktop-app.md)) are different things. The PWA is a browser window that needs the server started by hand. The desktop app is a program that starts its own server and has its own window and updates. The page is the same, and the service worker and the manifest are served to both; the desktop window has no install prompt to show.

## Data model

None on the server. The web app manifest is `manifest.webmanifest` (name "PR Dashboards", short name "PR Dash", `start_url` and `scope` `/`, `display` `standalone`). `theme_color` is the `--pwa-bar` token and `background_color` the `--pwa-page` token, fixed hex colours in the light `:root` block of `globals.css` (a glass page has no single colour), and the icons use `--pwa-accent`. Icons: 192 and 512 PNG, and a maskable 512 PNG.

## Code map

- [web/scripts/pwa-assets.mjs](../../web/scripts/pwa-assets.mjs): runs first in `pnpm -C web build`. Draws the icons as PNG with `node:zlib` and writes `web/public/manifest.webmanifest` and `web/public/icons/`, both git-ignored and left out of the `start.sh` source hash.
- [web/scripts/service-worker.mjs](../../web/scripts/service-worker.mjs): runs last. Writes `out/sw.js` from the export and the root `VERSION`.
- [web/src/app/offline/page.tsx](../../web/src/app/offline/page.tsx): the offline page, exported as `/offline/`.
- [web/src/lib/pwa.ts](../../web/src/lib/pwa.ts): `registerServiceWorker`, called from [providers.tsx](../../web/src/app/providers.tsx) in production builds. It is a normal module, so the CSP stays hash-only. [layout.tsx](../../web/src/app/layout.tsx) links the manifest and the icons.
- [server/internal/api/static.go](../../server/internal/api/static.go): serves `/sw.js` and `/manifest.webmanifest` without a session, with `Cache-Control: no-cache` and the types `text/javascript` and `application/manifest+json`.

## Key flows

1. Build: icons and manifest, `next build`, CSP hashes of the inline scripts, then `sw.js`.
2. Load: `registerServiceWorker` registers `/sw.js` with scope `/`. Install precaches the exported pages, `_next/static` files (the font files included), icons, cursors and the manifest, then activates at once.
3. Activate deletes every `prdash-` cache that is not the current one. The cache is named `prdash-v<VERSION>`, so a release replaces the old files.
4. Fetch: navigations are network first and fall back to the cached page, then to `/offline/`. Precached static files are served from the cache. Everything else goes to the network untouched.

## Outside calls

None.

## Rules and invariants

- The worker never handles `/api/`, `/events`, `/oauth/` or `/auth/launch/`, and these pages are not precached. No API response is ever cached.
- The CSP has `worker-src 'self'` and `manifest-src 'self'`, no inline script or style is added. `pnpm -C web build` fails on an inline style.
- `sw.js` is never cached by the browser (`no-cache`), so an update is picked up on the next load.

## Tests

- [web/scripts/pwa.test.ts](../../web/scripts/pwa.test.ts): tokens, PNG output, manifest fields, precache list (static only, never the private paths), cache name and offline fallback in the generated worker.
- [web/src/lib/pwa.test.ts](../../web/src/lib/pwa.test.ts): registration, no support, failed registration.
- [server/internal/api/static_test.go](../../server/internal/api/static_test.go): content types, `no-cache` and the CSP of the worker and the manifest, and the content types of fonts and cursors. [static_mime_test.go](../../server/internal/api/static_mime_test.go) `TestPinnedContentTypesDoNotDependOnThePlatform` checks that every extension the export serves (`pinnedTypes` in `static.go`) has a fixed type, because on Windows Go reads the registry.
