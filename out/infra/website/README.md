# Deploy getmux.app

The hosting stack creates a private S3 origin, one CloudFront distribution,
an ACM certificate and apex DNS records. The static files live in `out/site/`.
GitHub Actions uses the stack's OIDC role. The production job deploys only from
`muxmuxmux/mux` main (repository ID `1468176263`).

For the repository transfer, keep site deployment disabled while checking the
repository identity and OIDC subject. In an approved stack update select
`WebsiteDeployTrust=transition` if both exact subjects are needed across the
cutover. After verifying the new subject and site readback, use
`WebsiteDeployTrust=destination` to remove the old subject. The default
`legacy` trusts the original subject only. The trust change leaves the origin,
CloudFront distribution, DNS, site paths and cache policy intact.

## Initial setup

Register `getmux.app` and wait for the domain to delegate to its public
Route 53 zone. Keep the registrar and hosting cost approvals separate. The
stack uses standard AWS usage-based pricing. The deployment operator needs
the `smotana` profile and the correct public hosted zone ID. Create the stack
in `us-east-1` so CloudFront can use the ACM certificate. The AWS account must
have the existing GitHub OIDC provider for `sts.amazonaws.com`.

```sh
AWS_PROFILE=smotana aws cloudformation deploy \
  --region us-east-1 \
  --stack-name getmux-app-site \
  --template-file out/infra/website/hosting.yml \
  --capabilities CAPABILITY_IAM \
  --parameter-overrides "HostedZoneId=$MUX_SITE_HOSTED_ZONE"
```

Wait for the stack to finish. If certificate creation stalls, inspect the
stack events and verify registrar delegation and the ACM DNS validation
record before retrying. Check the CloudFront distribution shows `Deployed`.

Use these stack outputs as GitHub repository variables.

| Stack output | Repository variable |
| --- | --- |
| `BucketName` | `MUX_SITE_BUCKET` |
| `CloudFrontId` | `MUX_SITE_DISTRIBUTION` |
| `DeployRoleArn` | `MUX_SITE_ROLE_ARN` |

Set `MUX_SITE_DEPLOY_ENABLED` to `true` after the other values are in place.
Run **Deploy mux website** on `main`. After that, site changes to `main`
deploy automatically. The workflow waits for invalidation and compares the
public home and download pages byte for byte with the source tree.

## Verify a release

- Check the workflow finished successfully and the home and download pages
  open at [getmux.app](https://getmux.app/).
- Follow the download link in a signed-out browser and verify the public
  GitHub release and its expected assets.
- For a rollback, revert the site change on `main` and watch the deploy
  finish. Disable automatic deployment by clearing `MUX_SITE_DEPLOY_ENABLED`.
