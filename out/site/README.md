# getmux.app

The home page introduces mux as one inbox for chats and email. Its lead image shows the real portrait inbox with fictional data and the native channel sidebar open. An icon-only grid follows the hero. Keep the grid aligned with the app's `NetworkSpecs` registry and use the app's marks. Screen-reader labels and hover titles identify each icon.

Feature previews lead with Graph and Map, then show the combined chat and email timeline and other features. Each preview uses a screenshot from the app with fictional contacts and a short description.

The download section at the bottom of the homepage lists Android and macOS requirements and provides install links as each release becomes available. The site uses no scripts, analytics, or external assets.

Serve both legacy download URLs from `/download/index.html`, which immediately redirects to `/#download`. Deploy the HTML pages, `assets/`, `robots.txt`, and `sitemap.xml`. Serve the 404 page for unknown routes.

For local review, run `python3 -m http.server 8765 --bind 127.0.0.1 --directory out/site`. Check the hero on narrow and wide screens.
