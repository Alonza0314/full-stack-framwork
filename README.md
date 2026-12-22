# full-stack-framework

This is framework project for quickly build a website with full-stack (React + go).

## Develop Environment

| DevOpts | Version |
| - | - |
| OS | Ubuntu 25.04 |
| go | 1.26.2 |
| nodejs | v22.23.3 |
| pnpm | 12.30.1 (through corepack, pinned by `packageManager` in `web/frontend/package.json`) |

## Make

| Type | Command |
| - | - |
| Make all | `make` |
| Backend | `make backend` |
| Frontend | `make frontend` |
| Run | `make run` |
| Tidy | `make tidy` |
| Lint | `make lint` |
| Generate frontend openapi | `make openapi` |
| Docker image | `make docker` |
| Clean (build + db) | `make clean` |

`make` builds the backend binary and the frontend resources under the `build` directory.

## Execute

Setup the configuration file: [config.yaml](./config.yaml)

And run:

```bash
make run
```

## Install - Docker Compose

1. Check the config

    Modify system settings at `./docker/config.yaml`, e.g. the default login credential:

    ```yaml
    username: "admin"
    password: "0000"
    ```

    For other settings, make sure the change is reflected in `docker-compose.yaml` too.

2. Up the compose

    ```bash
    cd docker
    docker compose up -d
    ```

    The default db is stored at `/var/lib/system/db`, mounted in the compose file.

3. Down the compose

    ```bash
    docker compose down
    ```

## Security

- **Sessions in cookies.** Signing in sets an HttpOnly access-token cookie (15 minutes by default, `jwt.expiresIn`), an HttpOnly refresh-token cookie sent only to `/api/auth/refresh` (`jwt.refreshExpiresIn`, 30 days) and a readable CSRF cookie, all `SameSite=Strict` and `Secure` over HTTPS. No token is ever in a response body or in `localStorage`, so an injected script can't steal one. On a 401 the page renews the session once, then goes back to `/login`. Logout deletes the cookies; the tokens are not stored server-side, so a copied one stays valid until it expires.
- **CSRF.** Every state-changing `/api` request sends `X-CSRF-Token`: the CSRF cookie's value, bound to the account (any value before sign-in).
- **No CORS.** The backend sends no `Access-Control-Allow-*` headers, so only pages from its own origin can call the API.
- **Security headers** on every response: a strict `Content-Security-Policy` (everything from the site itself), `X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`, `Permissions-Policy`, and HSTS over HTTPS only.
- **Sign-in rate limits** (`rateLimit` in the config): every attempt per client IP and failed attempts per username, answering 429 with `Retry-After`.
- **Behind a reverse proxy**, list it in `trustedProxies` (IPs or CIDRs): only then are `X-Forwarded-For` (the client IP for the rate limits) and `X-Forwarded-Proto` (HSTS, `Secure` cookies) believed.

## Develop Steps

`web/openapi.yaml` is the single source of truth for the API.

1. Add or change the paths and schemas in `web/openapi.yaml`.
2. Run `make openapi` to regenerate the typescript client in `web/frontend/src/api` (never edit it by hand).
3. Implement the routes in the backend (`web/backend/internal/api_xxx.go` + `processor`).
4. Call them from the frontend through `api` in `web/frontend/src/apiClient.ts`.
5. Go to make!

For frontend development with hot reload, run the backend (`make backend && make run`) and then `pnpm dev` in `web/frontend`: Vite proxies `/api` to `http://localhost:8888`, or to `VITE_DEV_API_TARGET` if set.

## Frontend dependencies

The frontend uses pnpm through corepack, at the version pinned by `packageManager` in `web/frontend/package.json` (corepack checks its checksum). Once per machine: `corepack enable pnpm`.

| Task | Command (in `web/frontend`) |
| - | - |
| Install exactly what is locked | `pnpm install --frozen-lockfile` (what `make`, the Dockerfile and CI run) |
| Add / upgrade a dependency | `pnpm add <name>@<version>` (`-D` for build tools), then commit `package.json` and `pnpm-lock.yaml` together |
| Why is a package here | `pnpm why <name>` |

Settings in `web/frontend/pnpm-workspace.yaml` make a poisoned package harder to pull in:

- **Locked.** Installs use `--frozen-lockfile`: exactly the versions and checksums in `pnpm-lock.yaml`.
- **No new releases for a day.** `minimumReleaseAge: 1440`: a version published less than 24 hours ago is not installed. Set explicitly, so it is strict.
- **No dependency scripts.** Install scripts (`postinstall`, ...) run only for packages set to `true` under `allowBuilds`; each one is decided there (esbuild's is off: it does not need it).
- **No exotic sub-dependencies.** `blockExoticSubdeps: true`: no git or tarball URL dependencies.
- **Strict layout.** Code can only import what `package.json` declares.

`.dockerignore` keeps local `node_modules` and builds out of the image build.

See [CLAUDE.md](./CLAUDE.md) for the project conventions.
