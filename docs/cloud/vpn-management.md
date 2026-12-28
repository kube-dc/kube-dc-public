import {VpnForwardingDiagram, VpnSharedDiagram} from '@site/src/components/Diagram/VpnDiagrams';

# Manage VPN gateways and access

As an Organization administrator, create a gateway once, attach the Projects your team needs and decide who can reach each one. Members then [connect their own devices](vpn.md). Project administrators can [manage grants](#for-project-administrators) when you delegate that responsibility.

## How Shared gateways work

<VpnSharedDiagram />

A Shared gateway belongs to **one Organization**. Other Organizations can use the same external IP address on different ports. Each gateway has its own keys, attached networks and device rules. Within one Organization, people can use the same endpoint with different access.

Choose the gateway based on the address and clients your team needs.

| Choice | Address | Client options |
| --- | --- | --- |
| **Shared** | The provider’s VPN address, with a port allocated to each enabled protocol and transport. | WireGuard by default. Some providers also offer OpenVPN. |
| **Dedicated** | Its own external IP in a Project you select. A public address counts toward your Organization’s public IPv4 usage. There is no separate Dedicated gateway fee. | WireGuard, OpenVPN over UDP or TCP, or both clients, as offered by the provider. |

Either address can be internal. Confirm that people working outside the company network can reach the advertised endpoint. The Project that holds a Dedicated address only supplies its network connection. Attach that Project explicitly if people also need access to its workloads.

If you manage `VPNGateway` resources in Git, you can select an existing EIp in the address Project with `spec.exposure.dedicated.eipRef`. For a private installation, choose an EIp on the `cloud` network. Deleting the gateway preserves an EIp you supplied by name.

## Create a gateway

1. Open **Manage organization → Networking → VPN → Gateways** and choose **Create gateway**.
2. Enter a name, such as `team`. For Shared, leave **Own address in a Project** clear. For Dedicated, select it and choose **Project that holds the address**.
3. Choose the **Clients** you need. If you select OpenVPN, choose UDP, TCP or both. The client types and Shared or Dedicated choice are fixed after creation. For a router, custom ports, custom DNS servers or a specific client policy, open [Advanced connection settings](#change-connection-settings).

   ![Gateway step for team with WireGuard and OpenVPN selected, both UDP and TCP enabled for OpenVPN, and the address set to Shared](images/vpn-create-clients.png)

4. Under **Who may connect**, choose one policy for the whole gateway.

   | Policy | How the gateway decides for each attached Project |
   | --- | --- |
   | **Members with a Project role** | Grants full network access when an active Project member holds an allowed role through their groups. With the default `admin, developer` list, the Organization administrator group qualifies through `admin`. |
   | **Only people and groups granted access by name** | Requires active Project membership and an applicable grant for that Project and gateway. You can limit destinations and set an expiry date. |

5. Set **Devices per person**. Enable **Allow profiles for stock WireGuard and OpenVPN clients** for file-based connections and set **Profile valid for (days)**.
6. Review the settings and choose **Create gateway**. Continue with the first attachment. A gateway with no attached Project gives members no Project access.

Changing the access policy on an existing gateway re-evaluates all devices. Review who will retain access before you choose **Save gateway**. In role mode the gateway ignores existing named grants.

## Change connection settings

On the **Gateway** step, expand **Advanced connection settings**. To change an existing gateway, open its row menu, choose **Edit settings** and expand the same section.

If clients can reach the platform address directly, start with the defaults. The example below uses a router at `vpn.example.com` and enables WireGuard and both OpenVPN transports. It also adds AES-128-GCM to the two default ciphers. The MTU and MSS values illustrate a path with extra encapsulation. Leave both blank for automatic sizing.

![Advanced connection settings for vpn.example.com with three pairs of ports, MTU 1200, MSS 1160, three allowed OpenVPN ciphers and automatic authentication hash](images/vpn-gateway-settings.png)

| Setting | What to enter |
| --- | --- |
| **Custom DNS servers** | Select a primary and up to three fallback resolvers. Where enabled, choose **Enter a private IP address…** in any slot and type your DNS server’s IPv4 address. Choose **Restore site DNS** to clear the override. |
| **Advertised endpoint** | The IPv4 address or DNS name clients use, without a scheme or port. Leave blank to use the provider’s endpoint. |
| **Platform port** | The port on the platform address. For Shared, choose a different free port in the displayed range for each transport or let Kube-DC allocate them. |
| **External port** | The port clients contact on the router. Leave blank to use the platform port. WireGuard and OpenVPN need different UDP ports on the same address. |
| **Tunnel MTU** and **TCP MSS** | Optional limits in bytes. Keep MSS at least 40 bytes below MTU. The gateway can lower either limit to fit its links. |
| **Allowed OpenVPN ciphers** | Check the ciphers your clients may use. The defaults are AES-256-GCM and ChaCha20-Poly1305. Add AES-128-GCM if needed. Enable AES-256-CBC or AES-128-CBC only for clients that require CBC. |
| **Authentication hash** | CBC uses one hash per gateway. Choose SHA256, SHA384 or SHA512 and use the same hash on clients. **Automatic** uses SHA256. The selector stays disabled when only GCM or ChaCha20-Poly1305 is selected. These ciphers authenticate data directly. |

For your own DNS server, use an address from `10.0.0.0/8`, `172.16.0.0/12` or `192.168.0.0/16` outside Kube-DC and Project networks. Enter the address without a port. You can mix site resolvers and your own addresses. The gateway must have a route to the server, and the server must accept the gateway’s queries over UDP and TCP port 53. Saving the setting does not test connectivity or grant access to a private network.

Custom DNS applies to this gateway’s WireGuard and OpenVPN connections that use VPN DNS. The gateway answers authorized Project names and any private console names locally. For other names, it tries your selected servers in order if a server fails to respond. It still filters private answers outside the device’s access. Ask the provider to offer a missing resolver or to [enable a private console route](/platform/vpn-console). A DNS change can briefly interrupt connections. Existing profiles keep the same tunnel DNS address.

OpenVPN negotiates a cipher on each connection. The console puts GCM and ChaCha20-Poly1305 before CBC regardless of the order you check the boxes. If the client supports none of the allowed ciphers, the connection fails. WireGuard uses a fixed cipher suite.

For slower devices, try **AES-128-GCM** as the only allowed cipher if every client supports it. Adding it alongside AES-256-GCM still lets the server select AES-256-GCM. Test a representative device before changing the gateway for everyone.

### Forward ports through a router

Set **Advertised endpoint** to your router’s public IPv4 address or a DNS name that points to it. This example uses `vpn.example.com`. Choose an available external port for each transport. Kube-DC adds these ports to client profiles. You manage the router and DNS record.

<VpnForwardingDiagram />

1. Save the gateway. Expand its row and find **Forward to**. Copy the destination address and the platform ports shown there. This includes any ports that Kube-DC assigned automatically.
2. On the router, forward each external port to the corresponding platform port. For example, forward OpenVPN TCP `443` to TCP `52002` at the **Forward to** address. Skip any transports you left disabled.
3. Wait for **Ready**, then test each enabled transport from outside the router with a fresh profile. **Ready** confirms the platform side only.

For the same example in Git, see the [VPNGateway manifest](/platform/vpn#forward-ports-on-an-external-router).

### Apply changes to an existing gateway

If another administrator changes the settings while you edit, the console keeps your draft and pauses saving. Note the changes you want to keep. Choose **Discard draft and reload settings**, review the latest values and reapply your changes. Routine status updates do not require a page refresh.

Saving connection settings can interrupt active connections. Check the router rules after changing ports. Ask members to [replace profiles](vpn.md#replace-a-profile-after-a-gateway-change) marked **Gateway connection settings changed** under **Account → VPN**.

To remove an override, clear its field. To reset the OpenVPN selections, choose **Restore cipher and hash defaults**. Save the gateway and wait for **Ready** before reconnecting.

## Attach another Project and review access

1. On **Gateways**, expand `team` and choose **Attach Project**. This action is also in the gateway's row menu.
2. Select a Project from this Organization, choose **Attach** and wait for **Ready**. Adding a Project can briefly reconnect devices. Projects with overlapping networks need separate gateways.
3. Open **Project access**, select `team` and check the new column. Follow the [role](#give-a-group-access-through-a-role) or [grant](#grant-access-by-name) instructions below.
4. Ask a member to check **Account → VPN → Reaches**. For a newly attached network, WireGuard users should [replace their profile](vpn.md#update-a-profile-after-a-project-is-attached) and OpenVPN users should reconnect. **Devices** shows which WireGuard profiles need a route check.

Attaching a Project makes its network available to the gateway. Everyone who already meets the gateway policy for that Project becomes eligible. Review existing roles **before** attaching a sensitive Project.

## Read the Project access matrix

Select **Project access** and choose a gateway. Filter by user or group, or search for a name. The matrix shows configured access. **Connected now** shows live sessions.

For example, Acme’s `team` gateway accepts `admin` and `developer`. Its Builders group has `developer` in Backend. Its Analysts group has `developer` in Analytics.

| User or group | Backend | Analytics |
| --- | --- | --- |
| Builders | Full · developer | No access |
| Analysts | No access | Full · developer |
| Amira, a member of Builders | Full · developer | No access |
| Ben, a member of both groups | Full · developer | Full · developer |
| Organization administrators | Full · admin | Full · admin |

Amira and Ben import **different profiles** for the same gateway. Amira's profile can include the route to Analytics. The gateway still refuses her traffic to Analytics. A profile handles routing, and the gateway enforces each device's permissions.

For named grants, **Limited** lists the targets a grant covers. **Check group membership** means the directory couldn't confirm which group a grant refers to. Verify the group in **Grants** and **Users**. An inactive account, pending attachment or pending grant needs attention before you rely on the result. Connecting also requires a valid device and active membership.

### Give a group access through a role

To give Amira access to Analytics, decide whether the change should apply to her alone or to everyone in Builders.

- **One person** — Under **Users**, open **Manage groups** for Amira and add her to Analysts. Check the other permissions that group gives her first.
- **Everyone in Builders** — Under **Organization groups**, edit Builders, select **Add project access**, choose Analytics and assign `developer`. Save the group.

Use [Organization groups](team-management.md#organization-groups) only when members should also receive the corresponding Project permissions. To control VPN access separately for existing Project members, use a gateway with named grants. Refresh **Project access** to confirm the result.

## Grant access by name

1. On a gateway using named grants, open **Grants → Grant access**.
2. Choose the gateway, an attached Project, and a person or directory group. A grant doesn't add anyone to a Project. A person who leaves the Project loses access. Check **Needs attention** if they rejoin.
3. Set an expiry date if needed. Under **Reaches**, choose the whole Project or [specific targets](#limit-a-grant-to-some-targets).
4. Select **Grant access** and check **Project access**. Verify that other grants don't provide broader access.

Removing a grant removes its contribution to access. Other active grants still apply.

### Limit a grant to some targets

Choose **Only the Services, virtual machines or address blocks listed**. Add up to 32 targets per grant.

| Target | What it permits |
| --- | --- |
| Service | Its cluster address and its name through VPN DNS. |
| Virtual machine | The running VM’s platform-assigned Project address and its name through VPN DNS. Guest-only addresses are excluded. Access pauses during live migration. |
| Address block | A range inside the Project network. Use a network address such as `10.0.28.0/26`. |

Matching grants combine. A whole-Project grant covers every target in that Project. A deleted target stops working while the remaining targets keep working. Service changes usually take seconds. VM address changes can take about 30 seconds.

A gateway supports 64 distinct target lists across its Projects. Identical lists in the same Project share one entry. A grant over the limit or with an invalid address block shows **Needs attention** and gives no access. To change targets in the console, remove the grant and create a replacement.

### For Project administrators

An Organization administrator can select **Let Project admins grant access to their own Project** on a named-grant gateway. In your Project, open **Security → VPN access → Grant access**. Choose the gateway, person or group, optional expiry and targets. You can also remove grants on delegated gateways.

Turning delegation off stops Project administrators from changing grants. Existing grants remain active until removed or expired. Organization administrators retain control.

## Give someone a profile

Prefer self-service under **Account → VPN** so the member generates their own key. If someone outside the network cannot reach the console, use the gateway’s **Issue a profile** action. Select the recipient, choose a client and transfer the file through a private channel. The file contains their private key. Remove your copy after handoff.

For the private console path, select **Use VPN DNS** for WireGuard. If OpenVPN requires a browser sign-in, the member must be able to reach the sign-in and callback URLs **before** the tunnel opens. See [Connect to the console](vpn.md#open-the-console-through-the-vpn).

### Ask for a sign-in at every connection

For OpenVPN, select **Ask for a browser sign-in at every connection**. Only the device owner can approve a connection. Renegotiation within 12 hours doesn't prompt again. Check [client compatibility](vpn.md#connect) first. This setting applies only to OpenVPN.

## Manage devices and sessions

- **Devices** lists registered devices, expiry and route warnings. Organization administrators can also run `kube-dc vpn devices --all --gateway team`.
- **Connected now** lists current connections. Where your provider enables platform events, `VPNSessionStarted` and `VPNSessionEnded` record the person, device, public source address, Projects, timestamps and traffic. Organization administrators can subscribe through [VPN session events](event-webhooks.md#vpn-session-events).
- **Sleeping** means an idle Shared gateway has stopped its pods, normally after 30 days. Choose **Wake gateway** in its actions. A member with a device can select **Wake** under **Account → VPN**. A new registration also wakes it. The address, port and valid profiles stay the same. Dedicated gateways stay awake.

### Cut someone off

| Goal | Action |
| --- | --- |
| Retire a lost laptop | Revoke the device under **Devices** or use **Cut off this device** under **Connected now**. |
| Revoke all of one person’s devices on the gateway | Choose **Cut off the person**. Also remove the qualifying role or grants to prevent new registrations. |
| Remove access to one Project | Remove the relevant grants or group permissions. Check for access through other groups. |
| Detach a Project | Expand the gateway, locate the Project and confirm **Detach**. Devices stay registered. Check their remaining access. |
| Retire the gateway | Choose **Delete gateway**. This revokes all its devices. A replacement needs new profiles even if you reuse the name. |

Confirm that the affected session ends and check the resulting access in **Project access**. For infrastructure managed in Git, change the declarations too. See [VPN management through GitOps](/platform/vpn#gitops).
