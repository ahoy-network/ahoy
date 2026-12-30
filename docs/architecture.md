# Architecture

```
browser ──► web (nginx) ──┬─► /            static SPA (Vite build)
                          ├─► /api, /auth  ahoy-server (Go, Fiber v3)  ──► Postgres (ahoy)
agent (MCP client) ───────┴─► /mcp
                                              │  management SDK / OAuth / JWKS
                                              ▼
browser ──► iamkit (hosted sign-in) ◄───── iamkit ──► Postgres (iamkit)
```

- **BFF auth.** The SPA never sees a token. `/auth/login` starts OAuth code + PKCE against iamkit; `/auth/callback` exchanges the code and sets an httpOnly session cookie (tokens are encrypted at rest). API/MCP clients may instead send `Authorization: Bearer <iamkit token>`, validated offline via JWKS.
- **Tenant = iamkit organization**, read only from the token's `organization_id` claim.
- **Permissions as code.** `server/internal/permission` is the single catalog (`ahoy:workspace:read`, …) and the role presets (owner/admin/member/observer); `bootstrap` registers them in iamkit idempotently. Enforcement is the `Authorizer` port.
- **Hexagonal Go backend** with typed IDs, one error system, `Commands`/`Queries`/`Repository` ports and architecture tests that fail the build on layering violations. See [AGENTS.md](../AGENTS.md).
- **Open core from day 1.** Tenant resolution, billing, plans/quotas and signup are ports with single-tenant adapters in `platformoss`; every table carries `tenant_id`.

Why nginx for the web instead of embedding the SPA in the server binary: the Go image stays a tiny static binary with no frontend toolchain, the SPA gets proper cache headers and can be moved to a CDN without touching the API, and one origin for `/`, `/api` and `/auth` keeps cookies and the OAuth redirect URI simple.
