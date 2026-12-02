# Mux AI

Mux AI is mux's on-device assistant. It runs its agent loop inside Core and calls a model provider
the user chooses. This document describes how mux reaches those providers. The Mux AI engine (the
loop, its tools and its safety policy) is described separately.

## ChatGPT sign-in

A Mux AI provider account can be a ChatGPT plan. The user signs in with ChatGPT, and mux uses the
plan for inference. Mux owns this login. It never runs the Codex CLI, never uses Codex's client ID
and never calls ChatGPT's `backend-api`.

### Eligibility

Mux uses OpenAI's published [Sign in with ChatGPT for open-source and locally hosted
apps](https://developers.openai.com/siwc) flow, which is a preview. It relies on the eligibility the
docs give to "open-source and locally hosted apps". Mux runs on the user's own devices, with no
server, for personal use. Paid or remotely hosted apps would need OpenAI's interest form instead.
If OpenAI narrows the preview, the account shows as unavailable and the user can switch to an
OpenAI API key or another OpenAI-compatible endpoint.

### Protocol

- **Issuer:** `https://auth.openai.com`.
  - Authorize at `/api/accounts/authorize`.
  - Exchange and refresh tokens at `/api/accounts/oauth/token`.
  - Revoke at the `revocation_endpoint` named in the issuer's `/.well-known/openid-configuration`.
- **Grant:** the authorization-code grant with PKCE S256 and response type `code`. There is no
  client secret.
  - The verifier is 64 random bytes in base64url.
  - `state` and `nonce` are each 32 fresh random bytes per attempt.
- **Client registration:**
  - A first sign-in uses `client_id=dynamic_agent_client` and `agent_name_hint=mux`.
  - Its callback carries the issued client ID (`oaiapp_…`), which mux saves with the account. A
    first-sign-in callback without a client ID fails.
  - Later sign-ins for the same account use the saved client ID with `id_token_hint` and
    `login_hint`, and omit `agent_name_hint`.
  - A callback that names a different client ID than the saved one fails the sign-in.
- **Scopes and resource:** `openid profile email offline_access resource.invoke
  chatgpt.tokens.use.direct`, with `resource=https://api.openai.com/v1` on every authorize, exchange
  and refresh request.
- **Host ID:** every authorize request carries the required `ext_agent_host_id`. It is a
  per-install JWK thumbprint URI (`urn:ietf:params:oauth:jwk-thumbprint:sha-256:…`, RFC 9278) of an
  Ed25519 key generated once per install. It is the same for every account on that install.
- **Redirect:** `http://127.0.0.1:<port>/auth/callback`.
  - The host is always `127.0.0.1`, never `localhost`, and the path is always `/auth/callback`.
  - Mux tries port 1455 first, then lets the operating system pick a free port. The docs allow
    only the port to vary.
  - The authorize request and the code exchange use the same redirect URI, port included.
- **Token exchange:** a form-encoded POST with `grant_type=authorization_code`, the issued
  `client_id`, `code`, `code_verifier`, `redirect_uri` and `resource`.
- **Refresh:** a form-encoded POST with `grant_type=refresh_token`, `refresh_token`, the issued
  `client_id` and `resource`. It omits `scope` to keep the grant.
- **Token lifetimes:**
  - Access tokens last one hour.
  - Refresh tokens last 30 days and rotate on every refresh. A refresh token unused for 30 days
    expires, so the user signs in again.
- **ID token:** mux checks `iss`, `aud` (the issued client ID), `nonce` and `exp`.
  - It does not check the signature. The ID token arrives directly from the token endpoint over
    TLS, which OpenID Connect allows in place of a signature check for this flow.
  - It reads only the email and the plan type, for the account label.
- **Inference:** `POST https://api.openai.com/v1/responses` with `Authorization: Bearer <access>`,
  `stream: true` and `store: false`.
  - Mux sends the full context in `input` each time, never `previous_response_id`.
  - Mux's own instructions go in the `instructions` field. System-role input items are rejected.
  - The preview rejects these fields, so mux omits them: `background`, `conversation`,
    `max_output_tokens`, `max_tool_calls`, `metadata`, `moderation`, `prompt`,
    `prompt_cache_retention`, `safety_identifier`, `temperature`, `top_logprobs`, `top_p`,
    `truncation` and `user`.
  - Hosted tools (file search, code interpreter, image generation, computer use, hosted MCP) are
    not available.
- **Models:** `GET https://api.openai.com/v1/models` with the same bearer token. Mux lists the
  entries whose `visibility` is `list`. It shows `display_name` and sends `slug` as the model. Mux
  reloads the list when the user switches accounts.

### Flow

1. **Start.** The user picks **Accounts → Add account → Mux AI → Sign in with ChatGPT**. Core makes
   the verifier, `state` and `nonce`, and loads or creates the host ID.
2. **Listen.**
   - Core binds one HTTP listener on `127.0.0.1` only, never a wildcard or LAN address. It binds
     before the browser opens.
   - The listener serves only `/auth/callback` and returns 404 for every other path.
   - It lives until one valid callback arrives, the user cancels, or 10 minutes pass.
3. **Browser.** The app opens the authorize URL in the system browser, never in a WebView, because
   OpenAI's Google and Apple sign-in options refuse embedded WebViews.
   - On Android it uses a Custom Tab, falling back to an `ACTION_VIEW` intent.
   - On the Mac it uses the default browser.
4. **Callback.**
   - Core compares `state` in constant time and accepts only the first matching callback.
   - It exchanges the code, checks the ID token and saves the account.
   - The page tells the user they are signed in and can return to mux.
5. **Use.** Every Mux AI request through this account carries the current access token.
   - The token is refreshed before a request when it has less than 5 minutes left.
   - It is refreshed once after a 401, and the request is retried once.
   - The bearer token is sent only to the API host, never to any other host.
6. **Sign out.** **Accounts → Mux AI → Remove** revokes the refresh token at the issuer, then
   deletes the account's tokens and client ID from the device.
   - A failed revocation is retried with backoff a few times.
   - The local delete happens either way, and the user is told if the revocation could not be
     confirmed.
   - Revoking does not delete the registered client. The user can also disconnect mux in ChatGPT's
     settings.

### Refresh

- Refreshes for one account are serialized, because each refresh token can be used only once.
- The rotated refresh token is written to the secret store before mux uses the new access token.
- If the stored refresh token changed since the account was loaded, mux uses the stored one.
- These errors are permanent:
  - `invalid_grant`, `invalid_refresh_token`, `token_expired`, `refresh_token_expired`,
    `refresh_token_invalidated` and `refresh_token_reused`;
  - `invalid_client` or `unauthorized_client`;
  - a 401 from the refresh itself.
- A permanent error marks the account **Sign in again** under [account health](login-and-health.md).
  Mux never retries it, and the next sign-in reuses the saved client ID.
- Network errors and 5xx responses are transient. They back off exponentially, from 5 seconds up to
  5 minutes, and requests made during the backoff fail without contacting the issuer.

### Storage

- The account record lives in Core's [secret store](data-model.md#secrets) under
  `muxai/chatgpt/<account>`. It holds the refresh token, the issued client ID, the last ID token
  (sent only as `id_token_hint`), the email and plan label, and the **Sign in again** flag.
- The per-install host key and ID live under `muxai/chatgpt/host`.
- Access tokens stay in memory only.
- None of these values ever go in the database, the settings, the log, crash reports, the portable
  backup or a chat transcript. Errors that reach the log carry only the error code and the
  provider's message.

### Failure modes

| Failure | Behavior |
|---|---|
| Neither port 1455 nor any other loopback port can be bound | Sign-in stops with "Another app is using the sign-in port. Close it and try again." Mux never continues without its own listener. |
| User closes the tab or cancels in mux | The listener closes, the verifier is discarded, and the account stays unconfigured. |
| 10 minutes pass with no valid callback | Same as a cancel, reported as a timeout. |
| `state` mismatch, a request without a code, or a second callback | Answered 400 and ignored. The real callback can still arrive. |
| Callback with `error` (for example `access_denied`) and a matching `state` | Sign-in stops and shows the provider's message. |
| First-sign-in callback without a client ID, or a client ID that differs from the saved one | Sign-in stops. Nothing is saved. |
| Code exchange fails with `invalid_grant` | The code is discarded and the user starts the sign-in again. |
| ID token fails the `iss`, `aud`, `nonce` or `exp` check | Sign-in stops. Nothing is saved. |
| A hostile local app reaches the listener first | It cannot redeem a code without the verifier, and a forged callback fails the `state` check. If it holds every port, the bind fails and mux stops. |
| The app is killed while the browser is open | The listener is gone and the browser shows a connection error. The user starts the sign-in again. |
| Refresh fails permanently | The account shows **Sign in again**. Background turns that use the account are skipped, with the reason in the run log. |
| Refresh fails transiently | The request fails as unavailable and the refresh backs off. |
| `subscription_sharing_user_not_eligible` (403) | The provider's message is shown, with a suggestion to use an API key. |
| `subscription_sharing_usage_limit_exceeded` (429) or `subscription_sharing_usage_unavailable` (503) | A card in the chat. Plan-funded requests for that account pause. Mux never infers a reset time and never switches billing on its own. |
| Revocation fails on sign-out | Local tokens are still deleted, and the user is told the revocation could not be confirmed. |
| OpenAI changes or closes the preview | The account shows as unavailable and points the user to an API key. |
