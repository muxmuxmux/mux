# mux website

The public site at `getmux.app` introduces mux and lists what is available today.
The download page links to the public GitHub release. The app connects to its
sources from the device. This site serves static files.

## Hosting

GitHub Actions publishes the `site/` tree from `main` to a private S3 bucket.
CloudFront serves it over HTTPS using an ACM certificate and Origin Access
Control. Route 53 points `getmux.app` to the distribution. The home page is at
`/` and downloads are at `/download/`.

The production workflow exchanges a repository-bound GitHub OIDC token for
temporary AWS credentials. Its role can publish to the site bucket and refresh
that distribution. The workflow verifies both pages against the checked-out
source after the cache refresh completes.

The [deployment runbook](infra/website/README.md) covers initial setup and
verification.
