# Outlook setup

Outlook signs in with OAuth 2.0 (see [email.md](email.md#outlook-p1-at-the-users-request)), which
needs a Microsoft Entra app registration with a client ID. `most` never creates cloud resources (see
[safety.md](safety.md)), so the user registers it once, by hand, and enters its client ID in the
Outlook login. One registration serves every Outlook account and every device.

The registration costs nothing **[unverified for the Azure sign-up, see step 1]**, has no client
secret, and stays in the user's own directory.

## 1. Get a directory

Since June 2024 every new app registration must live in a directory (an Entra tenant); a personal
Microsoft account alone can no longer register apps. Use one of:

- an existing Entra tenant the user administers (for example a Microsoft 365 business or developer
  tenant); or
- a free Azure account, which creates a "Default Directory" tenant: sign up at
  `azure.microsoft.com/free` with the personal Microsoft account. The sign-up asks for a phone number
  and a card for identity checks; registering an app does not use paid services
  **[unverified: whether the sign-up still asks for a card, and that nothing is billed]**.

Registering the app in a work tenant needs that tenant's permission to register apps; a personal
tenant is simplest.

## 2. Register the app

1. Sign in at `entra.microsoft.com` with the account that owns the directory.
2. Go to **Identity** → **Applications** → **App registrations** → **New registration**.
3. **Name:** `most` (shown on Microsoft's consent screen).
4. **Supported account types:** **Accounts in any organizational directory (Any Microsoft Entra ID
   tenant - Multitenant) and personal Microsoft accounts (e.g. Skype, Xbox)**. `most` signs in
   through the `common` endpoint, which needs this choice; with "Personal Microsoft accounts only"
   the sign-in fails.
5. **Redirect URI:** platform **Public client/native (mobile & desktop)**, URI
   `https://login.microsoftonline.com/common/oauth2/nativeclient`.
6. Choose **Register**.

## 3. Check the platform settings

1. Open the new app → **Authentication**.
2. Under **Mobile and desktop applications**, make sure
   `https://login.microsoftonline.com/common/oauth2/nativeclient` is ticked or listed.
3. **Allow public client flows** can stay **No**: the authorization code flow with PKCE does not need
   it.
4. Do not add a client secret or certificate (**Certificates & secrets** stays empty).

## 4. Add the permissions

1. Open **API permissions** → **Add a permission** → **Microsoft Graph** → **Delegated permissions**.
2. Tick `IMAP.AccessAsUser.All`, `SMTP.Send` and `offline_access` (and `openid`, if it is not
   listed already).
3. Choose **Add permissions**. Admin consent is not needed for personal accounts; each user consents
   on the sign-in page.

`most` requests these as `https://outlook.office.com/IMAP.AccessAsUser.All` and
`https://outlook.office.com/SMTP.Send`, the Exchange Online names of the same permissions
**[unverified: that consent works without listing them under Office 365 Exchange Online too]**.

## 5. Copy the client ID

1. Open **Overview** and copy **Application (client) ID**, a GUID such as
   `00000000-0000-0000-0000-000000000000`.
2. In `most`: **Accounts** → **Add account** → **Outlook**, enter the Outlook address and paste the
   client ID. The client ID is not a secret; `most` keeps it for later sign-ins.
3. Sign in on Microsoft's page and accept the consent screen.

## Work and school accounts

A Microsoft 365 account signs in the same way, if its tenant allows it:

- the tenant lets users consent to apps from other publishers, or an admin of that tenant grants
  consent to the `most` registration (Microsoft shows "Need admin approval" otherwise);
- IMAP is on for the mailbox, and authenticated SMTP (SMTP AUTH) is on for the mailbox or tenant.

Whether a given work tenant allows this is **[unverified]** until tried; a work account may forbid
it by policy.

## Undoing it

- Removing an Outlook account in `most` deletes its tokens on the device. It does not revoke the
  consent; the user revokes it at `account.live.com/consent/Manage` (personal) or `myapps.microsoft.com`
  (work).
- Deleting the app registration stops every `most` sign-in that uses its client ID.
