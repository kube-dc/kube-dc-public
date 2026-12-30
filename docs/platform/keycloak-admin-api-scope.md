# Keycloak 26.8.2 and later: the admin API scope

From 26.8.2 on, Keycloak checks the audience of every token sent to its admin
REST API. A token is accepted only if its audience includes
`<keycloak>/admin/realms/<realm that issued it>`. The only thing that adds this
audience is the realm's built-in client scope `kc-admin-api`, and only when that
scope is one of the client's **default** client scopes.

When Keycloak upgrades to 26.8.2, it creates `kc-admin-api` in every realm but
links it only to `admin-cli` and `security-admin-console`. Any other client
then gets `401 Unauthorized` from the admin API, whatever roles its service
account holds.

## What uses the admin API

| Client | Realm | Used by |
|---|---|---|
| `kube-dc-admin-backend` (or the name in `KEYCLOAK_BACKEND_ADMIN_CLIENT_ID`) | master | The console backend: user and group lists, invitations, sign-up, VPN grants |
| `kube-dc-vm-ssh-directory` | master | Managed SSH and VPN: who belongs to which Organization |
| A hand-made directory reader the backend is configured with | master | Same as above |
| Integrations: service-account clients that keep `realm-management` roles | an Organization's realm | For example a provider's billing or onboarding service |

The manager signs in with `admin-cli`, so Keycloak upgrades never affect it.

## What the platform does

- **The manager (v0.9.40 and later)** makes `kc-admin-api` a default client
  scope of every client in the table. It acts when the scope first appears,
  that is, when a Keycloak pod of a new version starts. It also acts when it
  creates a client and when its realm sync finds an integration. It does not
  walk every Organization on a timer. It checks the master realm again six
  hours after its last good check, which also repairs a link that was removed
  by hand. On a Keycloak older than 26.8.2 it finds no such scope and changes
  nothing.
- **The fleet's Keycloak setup** (`setup-keycloak-oidc.sh`) links the scope
  to the backend's client when it creates that client on a new installation.
- **The backend** reuses an admin token for at most a minute. After a repair,
  the console and managed SSH recover within about a minute.

If the scope was linked to a client as an optional scope, Keycloak silently
ignores a request to make it a default one. The manager removes the optional
link first.

## Upgrade order

1. Upgrade the platform first, so the manager is v0.9.40 or later. With an
   older Keycloak, the manager has nothing to do yet.
2. Back up the Keycloak database.
3. Move Keycloak to 26.8.2 or later.
4. For each client, look for this line in the manager log:

   ```bash
   # Only the elected manager pod does this work, so read every pod's log.
   kubectl -n kube-dc logs -l app.kubernetes.io/name=kube-dc-manager -c manager --prefix --tail=-1 \
     | grep 'kc-admin-api'
   ```

   A client that already had the scope gets no line. The log then shows
   `Keycloak has the kc-admin-api client scope: checking every admin API client`.
5. Sign in to the console and do something that needs the admin API. For
   example, list or invite users in a test Organization. Then open the SSH tab
   of a managed virtual machine.

If the Keycloak upgrade comes first, the console reports `Failed to fetch users
from Keycloak`. VPN and SSH answer 503 with "access cannot be checked right
now" until the manager is upgraded or the scope is linked by hand.

## Check a client

```bash
KC=https://login.example.com          # your Keycloak
PASS=$(kubectl -n keycloak get secret keycloak -o jsonpath='{.data.admin-password}' | base64 -d)
TOKEN=$(curl -s -d grant_type=password -d client_id=admin-cli -d username=admin \
  --data-urlencode password="$PASS" "$KC/realms/master/protocol/openid-connect/token" | jq -r .access_token)
ID=$(curl -s -H "Authorization: Bearer $TOKEN" \
  "$KC/admin/realms/master/clients?clientId=kube-dc-admin-backend" | jq -r '.[0].id')
curl -s -H "Authorization: Bearer $TOKEN" \
  "$KC/admin/realms/master/clients/$ID/default-client-scopes" | jq -r '.[].name' | grep -x kc-admin-api
```

No output means that the scope is not a default scope of that client.

## Link the scope by hand

Use this when Keycloak was upgraded before the manager, or for a hand-made
client the platform does not know about. Use the same `KC` and `TOKEN` as
above. For a client in an Organization's realm, replace `master` in the paths
with that realm.

```bash
SCOPE=$(curl -s -H "Authorization: Bearer $TOKEN" "$KC/admin/realms/master/client-scopes" \
  | jq -r '.[] | select(.name == "kc-admin-api" and .protocol == "openid-connect") | .id')
for c in kube-dc-admin-backend kube-dc-vm-ssh-directory; do
  ID=$(curl -s -H "Authorization: Bearer $TOKEN" "$KC/admin/realms/master/clients?clientId=$c" | jq -r '.[0].id')
  [ "$ID" = null ] && { echo "$c: no such client"; continue; }
  # An optional link would make Keycloak ignore the default one: remove it first.
  curl -s -o /dev/null -X DELETE -H "Authorization: Bearer $TOKEN" \
    "$KC/admin/realms/master/clients/$ID/optional-client-scopes/$SCOPE"
  curl -s -o /dev/null -w "$c: %{http_code}\n" -X PUT -H "Authorization: Bearer $TOKEN" \
    "$KC/admin/realms/master/clients/$ID/default-client-scopes/$SCOPE"
done
```

Each client should answer `204`. Run the check above again to confirm.
Services that cached a token before the fix keep failing until the token
expires. That takes up to a minute for the backend, and up to the master
realm's access token lifespan for any other client.
