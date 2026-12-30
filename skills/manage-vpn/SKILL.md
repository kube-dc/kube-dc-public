---
name: manage-vpn
description: Configure Kube-DC Shared or Dedicated WireGuard and OpenVPN gateways, attach Projects, review VPN access, diagnose connections and replace device profiles.
---

# Manage Kube-DC VPN

Confirm the installation, Organization, gateway and intended users. Check existing access before creating a gateway, exposing a Service or changing Project roles.

## Choose a path

- **Hosted MCP.** Inspect `tools/list` on the signed-in Organization endpoint. Use `list` with `kind: vpn_gateways` for the caller’s reachable Projects and `kind: vpn_devices` for their device status. Organization admins can use `kind: vpn_admin` for settings, attached Projects and installation offerings. These are Organization-wide queries even on a Project URL. If a kind is absent, use the console or a supported CLI. The public docs endpoint has no tenant access.
- **CLI.** Check the active context. Use `kube-dc vpn gateways --org acme -o json` and `kube-dc vpn devices --org acme` with the actual Organization. `reachKnown: false` means access is undetermined. Verify membership and gateway health before changing permissions.
- **Console.** Members use **Account → VPN**. Organization admins use **Manage organization → Networking → VPN**. For settings, router forwarding or a new Project, read [gateway operations](references/gateways.md). In MCP the reference is `kube-dc://skill/manage-vpn/references/gateways.md`.
- **Installation.** VPN is opt-in. If unavailable, check [enablement](https://docs.kube-dc.com/platform/installation-vpn/) and [operator checks](https://docs.kube-dc.com/platform/vpn/). Enabling an installation or changing a public firewall requires separate operator authority.

## Check the access boundary

1. Shared means different Organizations can share an IP on distinct ports. Each gateway belongs to one Organization and has separate keys and policy. A Dedicated gateway has its own EIp. Its address Project still needs an attachment for workload access.
2. Check **Project access** before and after attaching a Project. A role-based gateway admits qualifying members of each attached Project. A named grant requires active membership. Review all matching person and group grants, their targets and expiry. A Project admin manages grants only where delegated. Avoid expanding general Project roles for a VPN-only request.
3. Check what the intended user can actually reach. Routes and a successful handshake alone do not prove access. Verify an allowed Service and the intended boundary with approved test destinations. Never edit generated peers, device owners, controller status or gateway Pods.
4. To see who is connected, use **Project access → Connected now**. Where the provider enables platform events, Organization admins can subscribe to `VPNSessionStarted` and `VPNSessionEnded` through [event webhooks](https://docs.kube-dc.com/cloud/event-webhooks/#vpn-session-events). These records hold personal data: limit who receives them.

## Connect or troubleshoot

- Each device needs its own profile. Have the user download it locally or run `kube-dc vpn profile team --engine wireguard --file team.conf` on their device. For OpenVPN use `--engine openvpn --file team.ovpn`. Keep profiles, private keys, certificates, tokens and QR codes out of chat, Git, logs and tool results. Never request profile output on stdout.
- If OpenVPN stops with `AUTH_FAILED` and asks for a browser sign-in at connect, the gateway requires it. Use a client that supports it: OpenVPN Connect, the OpenVPN 2.6 Community Client on Windows, Tunnelblick 4 on macOS or OpenVPN 3 Linux. The device owner approves the connection in the browser. The plain `openvpn` command and NetworkManager cannot complete browser sign-in.
- If there is no handshake, check the advertised endpoint before connecting, then verify the matching UDP or TCP forwarding rule. If IP traffic works but names fail, compare device DNS with VPN DNS. On macOS WireGuard, system DNS is the default. Choose VPN DNS for private Service and VM names and the optional tenant console path. For a VM, use `VM.ORGANIZATION-PROJECT.svc` or `VM.vm.ORGANIZATION-PROJECT.svc` if a Service has the same name. Normal console sign-in still applies.
- For `profileSettingsChanged`, replace the affected profile locally. For a newly attached Project, replace a WireGuard profile missing the route or reconnect OpenVPN. Verify the replacement before revoking the old device where the device limit permits. Removing a device leaves the owner's eligibility in place.
- For repeated disconnects, compare timestamps with the observed generation, gateway readiness, rollout history, client reconnect messages and profile expiry. A configuration rollout can interrupt sessions. Recurring drops with unchanged settings need separate diagnosis. Collect redacted timestamps and errors only.

See [connect a device](https://docs.kube-dc.com/cloud/vpn/) and [manage gateways](https://docs.kube-dc.com/cloud/vpn-management/).
