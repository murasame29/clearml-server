# SSO / SCIM integration stack

`compose.yaml` starts the Go apiserver, fileserver and nginx web container with Keycloak 26.8.2 as the SAML identity
provider. The realm in `keycloak-realm.json` has the users `ada` (group `clearml-admins`) and `grace` (group
`ml-engineers`). Every password, key and token here is a synthetic test value. The design is in `docs/auth/sso-scim.md`.

Ports (host, 127.0.0.1 only): web 39074, apiserver 39008, fileserver 39081, Keycloak 39080, and with the `compat`
profile the Python 2.4.0 reference apiserver 39018. The realm's ACS URL is `http://127.0.0.1:39074/api/sso/saml/kc/acs`,
so the browser must reach ClearML through the web container on 39074.

```bash
# SP signing key for single logout (never commit it). The apiserver runs as a non-root user, so it must be readable.
openssl req -x509 -newkey rsa:2048 -nodes -keyout "$KEYS/sp.key" -out "$KEYS/sp.crt" -days 30 -subj /CN=clearml-sso-test
chmod 0644 "$KEYS/sp.key"

cd test/sso
SP_KEY_DIR="$KEYS" SSO_ENABLED=true SCIM_ENABLED=true docker compose -p ssoscim up -d --build --wait

cd ../../web
E2E_BASE_URL=http://127.0.0.1:39074 E2E_API_URL=http://127.0.0.1:39008 npx playwright test e2e/sso.spec.ts

docker compose -p ssoscim down -v
```

`e2e/sso.spec.ts` expects a fresh stack (the first login must create the user) and skips itself when the server lists
no SSO provider. It also checks over SCIM that deactivating a user blocks SAML login, issued tokens and API keys.

## Regression with SSO and SCIM disabled

Without `SSO_ENABLED` and `SCIM_ENABLED` both stay disabled, which is the default. The full Playwright suite then runs
against the same stack, and the `compat` profile adds the Python reference on its own stores for `test/compat`:

```bash
SP_KEY_DIR="$KEYS" docker compose -p ssoscim --profile compat up -d --build --wait
(cd ../../web && E2E_BASE_URL=http://127.0.0.1:39074 E2E_API_URL=http://127.0.0.1:39008 npx playwright test)
# COMPAT_ACCESS_KEY / COMPAT_SECRET_KEY: the default webserver credentials of apiserver/config/default/secure.conf
COMPAT_REFERENCE_URL=http://127.0.0.1:39018 COMPAT_CANDIDATE_URL=http://127.0.0.1:39008 \
  COMPAT_ACCESS_KEY=... COMPAT_SECRET_KEY=... go test -tags integration -count=1 ./test/compat/...
```

Run the Playwright suite and `test/compat` on separate fresh stacks, because both create data.

## Multiple companies

`compose.multicompany.yaml` adds a second company and maps the groups `team-a` and `team-b` to companies
(`docs/auth/rbac.md` §1.5). The realm has `ken` (both groups) and `lin` (`team-a`). On a fresh stack:

```bash
docker compose -f compose.yaml -f compose.multicompany.yaml -p <name> up -d --build --wait
SSO_WEB_URL=http://127.0.0.1:39074 SSO_API_URL=http://127.0.0.1:39008 SSO_KEYCLOAK_URL=http://127.0.0.1:39080 \
  go test -tags integration -count=1 ./test/sso/
```

`KEYCLOAK_REALM_FILE` replaces the realm file when the ports are changed (the realm holds the ACS URL).

## RBAC screens

`compose.rbac.yaml` turns RBAC on and maps `clearml-admins` (`ada`) to an admin of the default company, who makes the
first grants. Use it with the multicompany overlay on a fresh stack. `e2e/rbac.spec.ts` skips itself when SSO or RBAC is off.
With RBAC on, queue changes are admin only, so pass an admin or system credential to the E2E seeding through
`E2E_ACCESS_KEY` and `E2E_SECRET_KEY` (for example the default `webserver` credential of `apiserver/config/default/secure.conf`).

`test/rbac` checks the API decisions and list filtering against the same stack started with RBAC and SCIM on:

```bash
RBAC_API_URL=http://127.0.0.1:39008 RBAC_ACCESS_KEY=<system key> RBAC_SECRET_KEY=<system secret> \
  RBAC_SCIM_TOKEN=synthetic-scim-token-0001 go test -tags integration -count=1 ./test/rbac/
```
The server does not enforce access yet, so it only checks what the screens show.

```bash
SSO_ENABLED=true docker compose -f compose.yaml -f compose.multicompany.yaml -f compose.rbac.yaml -p <name> up -d --build --wait
(cd ../../web && E2E_BASE_URL=http://127.0.0.1:39074 E2E_API_URL=http://127.0.0.1:39008 npx playwright test e2e/rbac.spec.ts)
```
