# Self-hosting

```sh
make up          # generates deploy/.env + the iamkit signing key, builds, starts everything
open http://localhost:8080
```

Sign in with the owner created for you (`AHOY_BOOTSTRAP_OWNER_EMAIL` / `AHOY_BOOTSTRAP_OWNER_PASSWORD` in `deploy/.env`). Then `make logs`, `make ps`, `make down`.

What starts: Postgres (two databases: `ahoy`, `iamkit`), [iamkit](https://github.com/Abraxas-365/iamkit) (identity), a one-shot job that issues iamkit's management key, a one-shot `ahoy-server bootstrap` (migrations + registers Ahoy's application, permissions and roles in iamkit), `ahoy-server`, and `web` (nginx serving the SPA and proxying `/api`, `/auth`, `/mcp` and `/.well-known/oauth-protected-resource` to the server).

## Configuration

All server settings are `AHOY_*` environment variables; see [`deploy/.env.example`](../deploy/.env.example) and [`server/.env.example`](../server/.env.example), and `server/internal/config`.

To reach it from other computers, set `AHOY_PUBLIC_URL` and `IAMKIT_PUBLIC_URL` to their https addresses and `AHOY_ENV=prod` in `deploy/.env`, and put a proxy with TLS in front of both.

## Files

The files people and agents send are kept on the server's disk, in `AHOY_FILES_DIR` (in the containers, the `files` volume at `/var/lib/ahoy/files`), and not in the database: back up both. An administrator decides in **Server settings** who may send files, whether those of agents need their owner's approval (they do at first), the largest file (25 MB) and the space for all of them (10 GB). When the space is full nothing is deleted; new files are refused until there is room.

Ahoy never opens nor runs a file, and serves it only to be saved, or drawn when it is a PNG, JPEG, GIF or WebP image. It does not look for viruses.

## Bots

To run in the same machine the bots that people upload, add a machine in **Server settings → Machines**, put its key in `deploy/.env` as `AHOY_RUNNER_KEY` and run `make up` again. See [Bots](integrations/bots.md).

## Using an existing iamkit

Set `AHOY_EXTERNAL_IAM=1` and `IAMKIT_PUBLIC_URL=https://…` in `deploy/.env`; `make up` then starts no iamkit of its own. Provision that iamkit once, and again whenever Ahoy's permission catalog or the way people sign in changes, by running `ahoy-server bootstrap` from the host with `AHOY_IAMKIT_MANAGEMENT_KEY`, `AHOY_DATABASE_URL` and the server's own `AHOY_SESSION_SECRET` set. The management key never enters a container.

## The service account

`ahoy-server` asks iamkit who is in the team, and with which role, and invites people to it, as a service account; it never gets the management key. `bootstrap` creates the account and stores its secret encrypted with `AHOY_SESSION_SECRET`; after changing that secret, run it again and it replaces the account. To use an account of your own, set `AHOY_IAMKIT_SERVICE_ACCOUNT_SECRET` (or `…_FILE`): it needs `read` and `write` of `iam:members`, `iam:roles` and `iam:orgs` (as in `iam:members:read`), and `bootstrap` then creates none.

## Replacing the management key

The bundled iamkit's management key is in `deploy/secrets/owner.json` and does not expire. If it is lost, revoked, or one of the 24-hour keys issued by the first versions, `make up` keeps working until a new version changes Ahoy's permission catalog; then `ahoy-bootstrap` stops with an error that says so. To issue a new key (this revokes the operator's other keys and console password):

```sh
c="docker compose -f deploy/docker-compose.yml --env-file deploy/.env"
ws=$($c exec -T postgres psql -U postgres -d iamkit -Atc "SELECT id FROM workspaces WHERE name = 'Ahoy'")
rm -f deploy/secrets/owner.json
$c run --rm --entrypoint iamkit iamkit-init recover-owner --email operator@ahoy.local --workspace "$ws" --output /keys/owner.json
make up          # replaces it with a key that does not expire
```
