# getmux.app

The home page introduces mux as an open-source inbox for chats, email and calendars that runs on your devices. The hero shows the inbox with its sidebar. A supported-app icon list follows the hero. Keep the list aligned with the app's `NetworkSpecs` registry and use the app's marks. Screen-reader labels and hover titles identify each icon.

The Graph and geographic Map lead the feature previews. Keep Photos within the Map preview and preserve map attribution. The connection diagram shows direct provider connections and encrypted Device Sync between two devices on the same local network. Give each feature its own section and use genuine, full-frame app screenshots with fictional data. Link each preview to its full-size image.

The download section at the bottom of the homepage lists Android and macOS requirements and provides install links as each release becomes available. The site uses no scripts, analytics, or external assets.

Serve both legacy download URLs from `/download/index.html`, which immediately redirects to `/#download`. Deploy the HTML pages, `assets/`, `robots.txt`, and `sitemap.xml`. Serve the 404 page for unknown routes.

For local review, run `python3 -m http.server 8765 --bind 127.0.0.1 --directory out/site`. Check the hero on narrow and wide screens.
