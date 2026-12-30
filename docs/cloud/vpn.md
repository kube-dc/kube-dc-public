import {VpnConnectDiagram, VpnConsoleDiagram} from '@site/src/components/Diagram/VpnDiagrams';

# Reach your Projects through VPN

Connect your computer or phone to a private Service, database or virtual machine (VM) without publishing it on the internet. Use a separate profile for each device. Standard installations also let you sign in at the usual console URL through VPN DNS. Look for **Console via VPN DNS** on your gateway.

<VpnConnectDiagram />

Setting this up for a team? See [Manage VPN gateways and access](vpn-management.md).

## Before you begin

- Your provider must enable VPN for your Organization. An administrator must attach a Project to a gateway, allow profiles and give you access through a role or a named grant.
- Open **Account → VPN** from the account menu. Find your gateway and check **Reaches**. If the Project is missing, ask your administrator to check **Project access**.
- Install a client offered by the gateway. Use the WireGuard app on macOS, iOS, Windows or Android, or `wg-quick` on Linux. For OpenVPN, use OpenVPN Connect or another [compatible client](#connect).
- Check that you can reach the endpoint from your location. A gateway with a private address may require a company network. If the console is private, ask your administrator to [issue your first profile](vpn-management.md#give-someone-a-profile) securely.

## Download a profile

### In the console

1. Under **Account → VPN**, select **Profile** next to your gateway.
2. Select the **Client**, then enter a recognizable **Device name**, such as `work-mac`.
3. For WireGuard, choose a [DNS setting](#wireguard-dns).
4. Select **Download profile**. Under **Your devices**, note the gateway name, tunnel IP and expiry date. Use those details to identify the profile after import.

The browser generates a private key on the computer that downloads the file. Keep the profile private. Anyone with a copy can try to use that device’s identity. If you lose the file, revoke the device and download a replacement.

### WireGuard DNS

Choose how your device resolves names. Both settings use the same private routes and access rules. General internet traffic keeps using your usual connection.

| Setting | Project resources | Tenant console | When the tunnel is down |
| --- | --- | --- | --- |
| **Keep device DNS** | Connect by IP address or use names your own resolver already knows. | Uses the normal direct path. | Your usual DNS keeps working. |
| **Use VPN DNS** | The gateway resolves Service names you can use. Choose this for database connections that verify a hostname. | Uses the tunnel if the gateway shows **Console via VPN DNS**. | On Apple devices, public names can also stop resolving until you deactivate the tunnel. |

For your own WireGuard downloads, the console defaults to **Keep device DNS** on macOS, iPhone and iPad. Other browsers and profiles issued for someone else default to **Use VPN DNS**.

### With the CLI

Run `kube-dc vpn profile --help` and check for `--dns`. If your CLI lacks this command or flag, [download the profile in the console](#in-the-console) or install a compatible CLI from your provider.

Use a [signed-in CLI context](cli-kubeconfig.md) for your Organization. Run `kube-dc vpn gateways` to find your gateway. The examples use `team`. Run **one** profile command for the device.

```bash
kube-dc vpn profile team --engine wireguard --dns vpn --name laptop --file laptop.conf
```

For OpenVPN, use the following command.

```bash
kube-dc vpn profile team --engine openvpn --name laptop --file laptop.ovpn
```

WireGuard also accepts `--dns system` and `--dns auto`. The CLI default, `auto`, keeps device DNS on macOS and uses VPN DNS on other systems or when an administrator issues a profile with `--for`. The CLI registers the device and writes the file. Your VPN client makes the connection.

On Linux and Windows, the CLI can also [connect without a profile](vpn-connect-cli.md).

## Connect

| Client | Connect | Disconnect |
| --- | --- | --- |
| WireGuard app | Import the `.conf` file, select the tunnel and choose **Activate** or turn on the switch. | Deactivate the tunnel. |
| WireGuard on Linux | Store the file as `/etc/wireguard/kubedc.conf` with permissions `0600` and run `sudo wg-quick up kubedc`. | Run `sudo wg-quick down kubedc`. |
| OpenVPN Connect, Tunnelblick, OpenVPN GUI or NetworkManager | Import the `.ovpn` file and connect. | Disconnect in the client. |
| OpenVPN on Linux | Run `sudo openvpn --config laptop.ovpn` in a terminal. [Check DNS](#names-do-not-resolve) separately. | Press Ctrl+C. |

If OpenVPN offers both transports, the profile tries UDP first and switches to TCP after 10 seconds without an answer.

**If OpenVPN asks you to sign in**, check the device name and source address in the browser, then select **Sign in and connect**. Only the device owner can approve it. Close any prompt you didn't initiate. This mode requires OpenVPN Connect, the OpenVPN 2.6 Community Client on Windows, Tunnelblick 4 on macOS or OpenVPN 3 Linux (`openvpn3 session-start --config laptop.ovpn`). The plain `openvpn` program and NetworkManager can't complete this sign-in.

### Verify your connection

1. In WireGuard, check **Latest handshake** after requesting a Project resource. In OpenVPN, check that the client reports a connection.
2. Test an address and port you know should answer. For example, for an HTTP Service named `web` on port 80 in the `backend` Project of `acme`, run the following command with VPN DNS active.

   ```bash
   curl --connect-timeout 5 http://web.acme-backend.svc.cluster.local/
   ```

3. Check for the expected application response. With device DNS, use the Service IP for this HTTP test. For HTTPS or a database, keep certificate and hostname verification enabled.
4. Open **Account → VPN → Your devices** or run `kube-dc vpn status` to review recent connections. A successful handshake alone doesn't confirm access to a particular Service.

## Open the console through the VPN

<VpnConsoleDiagram />

1. Check for **Console via VPN DNS** next to your gateway. For WireGuard, choose **Use VPN DNS** when downloading. For OpenVPN, use a client that applies the DNS settings from the gateway.
2. Connect and wait for the handshake. Open the **same HTTPS console URL** you use directly and sign in to your Organization. Leave the hostname in the URL so the browser can verify its certificate.
3. To verify the path, check the remote address of a fresh console request in your browser’s network tools. Through VPN, it matches the tunnel **gateway** address, such as `172.29.0.1`. Your device has a different address. A browser using an independent DNS resolver can still take the direct path.

If your current WireGuard profile already uses VPN DNS, reconnect and start a fresh browser session. To switch an existing profile while disconnected, set **DNS servers** to the gateway’s single tunnel address from the `/32` entry in **Allowed IPs**, omitting `/32`. If unsure, download a profile with the desired setting.

The VPN provides a route to the tenant console. Sign-in, Organization membership and Project permissions still apply. The platform admin console keeps its existing connection.

## What you can reach

| Target | Address |
| --- | --- |
| Pod or VM | Its Project IP, for example `ssh user@10.0.28.8`. |
| Kubernetes Service | Its cluster IP or, with VPN DNS, `SERVICE.ORGANIZATION-PROJECT.svc.cluster.local`. The shorter `web.acme-backend.svc` also works with the gateway resolver. |
| Virtual machine | Its Project address or, with VPN DNS, `VM.ORGANIZATION-PROJECT.svc`, for example `ssh ubuntu@build.acme-backend.svc`. If a Service with a cluster IP has the same name, that name reaches the Service. Use `VM.vm.ORGANIZATION-PROJECT.svc` for the VM itself. |
| Managed database | The hostname from its ServiceBinding Secret, such as `mydb-rw.acme-backend.svc`. Keep the supplied TLS settings, including `sslmode=verify-full` and `ca.crt` for PostgreSQL. |

The gateway enforces your access for each device. A [limited grant](vpn-management.md#limit-a-grant-to-some-targets) can restrict you to specific Services, VMs or address blocks. The list of routes in a profile can be longer than the list of Projects you can use.

The tunnel blocks access to other Organizations, unauthorized Projects, other clients, the Kubernetes API and unrelated platform services. Workloads cannot initiate connections to your computer through it.

## Replace a profile after a gateway change

If **Account → VPN** shows **Gateway connection settings changed**, download a fresh profile for each listed device. Import it, switch to the new profile, and verify your connection. Then revoke the old device. If you're at your device limit, revoke an unused profile first.

The warning covers endpoint changes, WireGuard MTU changes, and OpenVPN cipher or hash changes. Reconnect for a new OpenVPN tunnel MTU. The gateway applies TCP MSS limits to new TCP connections.

## Update a profile after a Project is attached

**Account → VPN** shows **Update your WireGuard profile** when a Project you can use has a network missing from the downloaded routes. For older profiles the console compares download and attachment dates. It can't inspect a file you edited or imported.

| Change | What to do |
| --- | --- |
| You gain a role or grant on a network already in your profile | Use the same profile. The gateway updates the rules. |
| A Project adds a network missing from your WireGuard profile | Download and import a fresh profile. Switch tunnels and test the new Project before revoking the old device. If all slots are full, revoke an unused device first. |
| A Project joins your OpenVPN gateway | Reconnect to receive the updated routes. |
| An administrator removes your access | The gateway blocks the affected destinations. A route left on your computer doesn't grant access. |

## Devices, expiry and revocation

Profiles expire after the period your administrator sets, 30 days by default. Each download registers a device. Your Organization can limit devices per person and has a separate shared device allowance across its Shared gateways.

To retire a device, open **Your devices**, find the matching tunnel IP and confirm **Revoke device**. From the CLI, run `kube-dc vpn devices`, then `kube-dc vpn revoke DEVICE_ID` with the ID from that list. Revocation ends the connection and invalidates the file. Recreating a deleted gateway with the same name also requires fresh profiles.

## Troubleshooting

### Connected, but nothing answers

**If websites stop loading, deactivate the tunnel first.** WireGuard can display **Active** before a handshake completes.

1. Compare the gateway, endpoint and device tunnel IP in **Account → VPN** with the imported profile. A replacement gateway can reuse an endpoint with different keys. Import the current profile if they differ.
2. For a sleeping gateway, select **Wake** and wait for **Ready**. Check **Latest handshake** after reconnecting. If it stays empty, verify that your network permits UDP to the displayed host and port.
3. If the handshake succeeds, check **Reaches**, the destination port and any route warning. A home or office network that overlaps a Project can also send traffic to the wrong place.
4. For help, share the gateway name, tunnel IP, handshake time and error text. Keep the profile and private key private.

### Names do not resolve

- On a Mac, choose **Keep device DNS** for independent internet name resolution. You can also clear **DNS servers** on a disconnected profile to keep the existing keys and routes.
- If an IP works but a Service or VM name fails, check [WireGuard DNS](#wireguard-dns). Plain OpenVPN on Linux requires separate DNS integration. Use NetworkManager if the gateway permits it, or configure the appropriate resolver integration for your distribution.
- The gateway answers permitted Project names and forwards public queries to the servers selected by the Organization administrator or the provider. Keep your profile pointed at the gateway when using VPN DNS. It filters names and private answers outside the device's permitted networks. For a private console, confirm that your provider enabled the [console path](#open-the-console-through-the-vpn).

### Short Project names

Use the full Service or VM name, ending in `.svc.cluster.local`. OpenVPN sends at most ten search domains, starting with full Project zones. With more than five Projects some short forms can be missing. Windows clients can use only the first search domain.

### Large transfers stall over WireGuard

If small requests succeed but TLS handshakes or downloads stall, check the profile for an `MTU` line. Import a fresh profile to use the gateway’s tunnel size.

### Access returns slowly after you are added to a Project

WireGuard retries automatically. OpenVPN can wait for its handshake window, typically 60 seconds. Disconnect and reconnect to try again.

## For Organization administrators

Open **Manage organization → Networking → VPN**. Choose the task you need in the [administration guide](vpn-management.md).

- <span id="create-a-gateway" />[Create a gateway](vpn-management.md#create-a-gateway) or <span id="attach-another-project-and-review-access" />[attach another Project](vpn-management.md#attach-another-project-and-review-access).
- [Review who can connect](vpn-management.md#read-the-project-access-matrix), <span id="grant-access-by-name" />[grant access by name](vpn-management.md#grant-access-by-name) or <span id="limit-a-grant-to-some-targets" />[limit a grant to certain targets](vpn-management.md#limit-a-grant-to-some-targets).
- <span id="ask-for-a-sign-in-at-every-connection" />[Require OpenVPN sign-in](vpn-management.md#ask-for-a-sign-in-at-every-connection) or <span id="give-someone-a-profile" />[issue a profile](vpn-management.md#give-someone-a-profile).
- <span id="a-gateway-that-sleeps" /><span id="a-record-of-connections" />[Wake a gateway or review sessions](vpn-management.md#manage-devices-and-sessions) and <span id="cut-someone-off" />[revoke access](vpn-management.md#cut-someone-off).

## For Project administrators

See [Manage delegated Project grants](vpn-management.md#for-project-administrators).
