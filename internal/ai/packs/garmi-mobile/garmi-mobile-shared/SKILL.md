---
name: garmi-mobile-shared
description: Share .gox pages and feature modules between a Garmi web app and its iOS/Android app (platforms frontmatter, the mobile layout, garmi g mobile-app --web). Use when adding or changing pages or modules that must also run on mobile.
---

# Shared web + mobile code

A Garmi mobile app is Go: the same `.gox` pages and `modkit` modules as the web app,
compiled for `GOOS=ios`/`android` with gomobile and served in-process (127.0.0.1, token
guarded) to a native WebView. There is no separate JavaScript app.

- Create one that shares a web app: `garmi mobile init shop --web web --app-id com.acme.shop`
  (same as `garmi g mobile-app`). It reads the web app's `site.Files`, `site.Globals` and
  `site.Data`, so the web app's `site.go` is the single source of pages and page data.
- A page ships to mobile only if its frontmatter lists the platform:

  ```yaml
  ---
  layout: main
  platforms: [web, ios, android]
  ---
  ```

  Pages without `platforms` are web-only (`[web]` is the default).
- Mobile builds replace the layout of every page with `layouts/mobile.gox` (created in the
  web app by the generator). Keep it small: viewport `viewport-fit=cover`, safe-area padding
  with `env(safe-area-inset-*)`, no desktop navigation.
- Put shared business logic in `libs/<name>` feature modules and list them in both apps'
  `Imports`; declare the dependency in each `project.yaml`. Never import one app from another
  except the web app's `site` package, which the generator wires for you.
- Preview without a device: `garmi mobile dev [project]` (desktop browser, live reload;
  `GARMI_MOBILE_PLATFORM=android` renders the Android page set).
- Check: `garmi run build <mobile>` and `garmi run test <mobile>`, `garmi graph --validate`,
  `garmi lint boundaries`.
