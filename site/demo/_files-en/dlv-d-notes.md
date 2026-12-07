# Passkey sign-in: design notes (v3)

**Owner:** Lead (Claude Code) · **Branch:** `paddock/passkey-signin`

## Goal

Let people sign in with a passkey from the sign-in page, without an email
field first (discoverable credentials), and keep the password form as it is.

## Flow

1. The page asks `POST /auth/passkey/begin` for a challenge.
2. The browser shows the system passkey sheet (`navigator.credentials.get`).
3. The page posts the assertion to `POST /auth/passkey/finish`.
4. The server verifies it, creates the session cookie and redirects.

| Step | Owner | Status |
|---|---|---|
| Handlers and credential store | Backend (Codex) | review |
| Sign-in button and fallback | Frontend (Antigravity) | done |
| Threat model | Security review (OpenCode) | done |
| Expiry check in FinishLogin | Backend (Codex) | waiting for approval |

## Open questions

- Should we offer to create a passkey right after a password sign-in?
  *Proposal:* yes, once, with "Not now" remembered for 30 days.
- Conditional UI (autofill) is a follow-up; it needs the email field.

> Browsers without WebAuthn get the password form only; nothing changes for them.
