# DAST (GitLab Browser-Based) Setup

The `dast` job in `.gitlab-ci.yml` runs GitLab's browser-based DAST against
`https://dbctl.wallex.dev` on version-tag pipelines (`v*`). dbctl is an
authenticated SPA, so DAST must log in before it can crawl. This doc explains
the auth wiring and the one-time provisioning required.

## How the auth wiring works

The `dast` job sets (see `.gitlab-ci.yml`):

| Variable | Value | Why |
|---|---|---|
| `DAST_AUTH_URL` | `https://dbctl.wallex.dev/login` | login page |
| `DAST_AUTH_USERNAME` | `dast-scan` | dedicated scan account (see below) |
| `DAST_AUTH_PASSWORD` | *(unset in YAML)* | comes from the masked CI variable `DAST_PASSWORD` |
| `DAST_AUTH_USERNAME_FIELD` | `css:#login-username` | unique id on the login form |
| `DAST_AUTH_PASSWORD_FIELD` | `css:#login-password` | unique id on the login form |
| `DAST_AUTH_SUBMIT_FIELD` | `css:#login-submit` | unique id on the login form |
| `DAST_AUTH_VERIFICATION_SELECTOR` | `css:#logout-btn` | only present once authenticated |
| `DAST_AUTH_VERIFICATION_LOGIN_FORM` | `false` | don't use the "no login form" heuristic |

The element ids live in `frontend/src/components/Login.tsx` (`#login-username`,
`#login-password`, `#login-submit`) and `frontend/src/App.tsx` (`#logout-btn`,
the Sign Out button in the authenticated sidebar).

DAST considers login successful when, after submit, the response is `< 400`,
an auth token is present, **and** `#logout-btn` exists in the DOM. That last
condition is why login must reach the authenticated app — not `/login` (error)
and not `/change-password`.

> **Do not set both `DAST_PASSWORD` and `DAST_AUTH_PASSWORD`.** The scanner
> treats them as the same setting and aborts:
> `cannot define DAST_AUTH_PASSWORD and DAST_PASSWORD as both configure the same setting`.
> Keep the password only in the `DAST_PASSWORD` CI variable.

## One-time provisioning

### 1. Create the `dast-scan` account

Use a **dedicated `viewer`** account, not `admin`. Browser DAST injects
SQLi/XSS/command-injection payloads into every authenticated endpoint it
reaches; a `viewer` cannot mutate cluster state, so the scan can't cause
destructive side effects in production.

Create it as admin (Settings → Accounts, or `POST /api/v1/admin/users`) with a
temporary password.

### 2. Clear `must_change_password` (important)

Admin-created accounts are flagged `must_change_password=true`
(`internal/api/handlers/users_admin.go`). Such a user is redirected to
`/change-password` after login, where `#logout-btn` does not exist, so DAST
verification fails.

Only the **self-service password change** clears the flag
(`pkg/core/auth/store.go` → `must_change_password = FALSE`). So:

1. Log in once as `dast-scan` with the temporary password.
2. Complete the forced password-change prompt, setting the final password.
3. Confirm `dast-scan` now logs straight into the dashboard (Sign Out visible).

### 3. Wire the CI variable

GitLab → Settings → CI/CD → Variables:

- `DAST_PASSWORD` = the **final** `dast-scan` password.
- Visibility: **Masked**.
- **Protected: unchecked** (the tag pipeline is not on a protected ref by
  default; a protected variable would be empty there).

## Running / re-running

DAST is tag-only and `allow_failure: true`, so it never blocks a release. It
scans the **live** site and reads `DAST_PASSWORD` at job runtime.

- After fixing the user or the variable, just **Retry the `dast` job** on the
  latest tag pipeline — no new tag or redeploy is needed.
- A fresh pipeline (new `v*` tag) also works but redeploys unnecessarily.

## Verifying success

In the `dast` job log (the job sets `SECURE_LOG_LEVEL: debug`), expect:

```
AUTH verifying if login attempt was successful
     true_when="HTTP status code < 400 and has authentication token and has element css:#logout-btn"
AUTH requirement is satisfied ... want="has element css:#logout-btn"
```

then the crawl and active-scan phases proceed. The diagnostic artifact is
`gl-dast-debug-auth-report.html`; its "RESULT" should read *authenticated*.

## Note: stale on-demand scan profile

A separate GitLab UI **on-demand DAST scan profile** may still exist with
`admin` and the old `css:input[autocomplete='username']` selectors. That is not
what the tag pipeline runs. Update it to `dast-scan` + the `#login-*` selectors,
or delete it, to avoid confusion.
