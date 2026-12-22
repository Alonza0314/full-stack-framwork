// The session lives in cookies the backend sets when signing in (see
// web/backend/internal/session.go):
//   - system_session / system_refresh: the JWTs, HttpOnly, so this code (or
//     an injected script) can never read them; the browser sends them.
//   - system_csrf: the CSRF token, readable here. Every state-changing
//     request sends it back in the X-CSRF-Token header (apiClient).
// Rename them together with the backend's cookie names.
const csrfCookieName = 'system_csrf'

// before sign-in the backend takes any non-empty X-CSRF-Token value
const anonymousCsrf = 'anonymous'

function readCookie(name: string): string | null {
  for (const part of document.cookie.split(';')) {
    const [key, ...rest] = part.trim().split('=')
    if (key === name) return decodeURIComponent(rest.join('='))
  }
  return null
}

// csrfToken is the value for the X-CSRF-Token header.
export function csrfToken(): string {
  return readCookie(csrfCookieName) || anonymousCsrf
}

// hasSession reports whether this browser looks signed in: the CSRF cookie
// lives as long as the session. The backend still decides (401).
export function hasSession(): boolean {
  return !!readCookie(csrfCookieName)
}

// forgetSession drops the readable cookie after the backend refused the
// session. The HttpOnly cookies are the backend's to delete (POST /api/logout).
export function forgetSession(): void {
  document.cookie = `${csrfCookieName}=; Max-Age=0; Path=/; SameSite=Strict`
}

// sessions used to keep the JWT in localStorage: drop a leftover one
try {
  localStorage.removeItem('token')
} catch {
  // storage blocked: nothing was stored either
}
