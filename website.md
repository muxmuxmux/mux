# Mux website

[Get Mux](https://getmux.app/) introduces an open-source, on-device inbox for multiple chat, email
and calendar accounts. The hero shows the inbox with its network sidebar. The first feature
previews show the genuine relationship Graph and geographic Map with fictional contacts. The
Map also shows its optional Photos layer and carries map attribution.
The header and hero link to downloads and the [Mux repository on GitHub](https://github.com/muxmuxmux/mux).
The supported apps appear as named icons.

A compact diagram shows a phone and a paired Mac on the same local network. Mux Device Sync
connects the two devices. In the example, the phone connects directly to external accounts.
The caption explains the encrypted device link and the direct connection to accounts.

Feature sections show a person's combined history, a Blast reaching several people, the inbox,
merged contacts and shared photos, multi-send, composer options, calls, calendar, Mux AI and
Matters. Each screenshot shows its original frame and proportions and opens at full size.
Captions identify distinct views that appear together. The homepage footer shows the mux wordmark
and copyright.

## Downloads

The home page's Download link jumps to the inline download section at the end of the page. The
section lists Android and macOS separately with their current requirements. The Android direct
download links to the latest release-variant APK in the public Mux releases repository, with its
`SHA256SUMS` and Corresponding Source. A Google Play internal beta link is for invited testers once
an active release is available to that list. Link to the official F-Droid listing once it serves
Mux. A macOS download points to the versioned Developer ID–signed, notarized artifact in the public
Mux releases repository. Show the current status until visitors can use the download. The legacy
`/download` and `/download/` URLs redirect to the homepage's download section.

## Hosting

GitHub Actions publishes the `out/site/` tree from `main` to a private S3 bucket. CloudFront serves
it over HTTPS. The workflow checks the homepage and legacy redirects against the sources after
cache invalidation. The [deployment runbook](out/infra/website/README.md) covers setup, publication,
and verification.
