# Mux website

[Get Mux](https://getmux.app/) introduces the combined chat and email inbox. The hero uses an
app screenshot with the channel sidebar open and buttons for the download section and the
[Mux repository on GitHub](https://github.com/muxmuxmux/mux). The header links to GitHub and
downloads. The supported apps appear as named icons, and the feature previews show Graph, Map,
and combined chat history in that order. Product screenshots use fictional contacts and messages.
The homepage footer shows the mux wordmark and copyright.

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
