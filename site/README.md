# getmux.app

The public site introduces mux as an on-device, open-source Android inbox. The home page describes the architecture and uses app screenshots with fictional data to show contact timelines and exact multi-send. It catalogs available inbox, messaging, calendar, mail, contact, tracking, nearby, and data features. Connector and device capabilities vary.

The download page links to public GitHub Releases. Store links and platform badges identify only published builds. The site uses no scripts, analytics, or external assets.

Serve the site with directory indexes for `/download/`. Deploy the HTML pages, `assets/`, `robots.txt`, and `sitemap.xml`. The 404 page is served for unknown routes. Site documentation stays in the source repository.

For local review, run `python3 -m http.server 8765 --bind 127.0.0.1 --directory site`. The feature claims follow the product docs and shipped connectors. [Beeper](https://www.beeper.com/) and [Mesh](https://onmesh.chat/en/) informed the site’s navigation and release-page structure.
