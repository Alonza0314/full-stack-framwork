import axios from 'axios'
import { Configuration, DefaultApi } from './api'
import { csrfToken, forgetSession, hasSession } from './auth/session'

// apiBaseUrl is where the backend's API lives. The backend serves this page
// too, so by default it is the page's own origin (any port, http or https,
// behind a reverse proxy or not). VITE_API_BASE_URL overrides it, but the
// session cookies are SameSite=Strict and the backend sends no CORS headers,
// so it must stay on the same site; `pnpm dev` proxies /api to the backend
// (vite.config.ts) instead.
export const apiBaseUrl = import.meta.env.VITE_API_BASE_URL || window.location.origin
const apiBasePath = apiBaseUrl

const axiosInstance = axios.create()

// every state-changing request carries the CSRF token (see auth/session.ts)
axiosInstance.interceptors.request.use((config) => {
  const method = (config.method ?? 'get').toLowerCase()
  if (!['get', 'head', 'options'].includes(method)) {
    config.headers.set('X-CSRF-Token', csrfToken())
  }
  return config
})

// A 401 means the access token (the session cookie, short-lived) was
// refused. If a session may exist, the refresh cookie is traded for a new
// one once (POST /api/auth/refresh, shared by every request that failed
// meanwhile) and the request is sent again. When that fails too the session
// is over: drop it and send the user back to /login, same as a manual
// logout. Module-level, so this can't use react-router's useNavigate - a
// hard redirect is the simplest way to force every component back to a
// clean, logged-out state. A 401 of sign-in itself (wrong password) is the
// login page's to show.
//
// So the backend must answer 401 only when its own session check fails.
// When a call it makes to another service is rejected, it answers 502 (or
// 403) instead - passing that 401 through would log the user out.
const sessionCalls = ['/api/login', '/api/logout', '/api/auth/refresh']
const retried = new WeakSet<object>()
let renewing: Promise<boolean> | null = null

// renewSession trades the refresh cookie for a new session, once for all
// the requests waiting on it.
function renewSession(): Promise<boolean> {
  renewing ??= api.refreshSession()
    .then(() => true, () => false)
    .finally(() => {
      renewing = null
    })
  return renewing
}

axiosInstance.interceptors.response.use(
  (response) => response,
  async (error) => {
    const config = error.config
    const url: string = config?.url ?? ''
    if (error.response?.status === 401 && !sessionCalls.some((path) => url.endsWith(path))) {
      if (config && !retried.has(config) && hasSession() && await renewSession()) {
        retried.add(config)
        return axiosInstance(config)
      }
      forgetSession()
      if (window.location.pathname !== '/login') {
        window.location.assign('/login')
      }
    }
    return Promise.reject(error)
  },
)

export const api = new DefaultApi(new Configuration({
  basePath: apiBasePath,
}), apiBasePath, axiosInstance)

export function extractErrorMessage(error: unknown, fallback: string): string {
  const message =
    typeof error === 'object' &&
    error !== null &&
    'response' in error &&
    typeof (error as { response?: { data?: { message?: string } } }).response?.data?.message === 'string'
      ? (error as { response?: { data?: { message?: string } } }).response?.data?.message
      : undefined

  return message || fallback
}
