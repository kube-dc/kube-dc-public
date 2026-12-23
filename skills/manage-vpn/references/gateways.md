# Gateway operations

Use the caller’s authenticated Organization endpoint. Check whether GitOps owns the gateway before editing. For a managed object change the reviewed source. For a direct edit use the VPN API or the explicit MCP operations below. Check `tools/list` for `vpnOperation` before using it. Older servers can ignore unknown tool arguments.

## Inspect first

`GET /api/manage-organization/vpn` returns the admin view in `data`, including `gateways`, `projects`, `grants`, `vpn` and `installation`. In hosted MCP call `list` with `{"kind":"vpn_admin"}`. Read the gateways in `items` and installation settings in `offerings`. Keep the actual `resourceVersion` and `editVersion` of the gateway you reviewed.

For personal access, use `GET /api/vpn/orgs/{organization}/gateways` and `GET /api/vpn/orgs/{organization}/devices`. Use the caller’s own session. For an authorization failure check the role and Organization. Never substitute platform credentials.

## Create

Replace sample names, ports and host. Check the installation's engines, Shared engines and free ports first. For a directly reachable address omit endpoint and port overrides. For Dedicated use `{"type":"Dedicated","dedicated":{"projectRef":"edge"}}` after verifying address quota. Exposure and engines are fixed at creation.

Example arguments for MCP `apply_manifest` on a Shared gateway behind a router, with access by named grants.

```json
{
  "vpnOperation": "create",
  "manifest": {
    "apiVersion": "kube-dc.com/v1",
    "kind": "VPNGateway",
    "metadata": {"name": "team", "namespace": "acme"},
    "spec": {
      "engines": ["wireguard", "openvpn"],
      "exposure": {"type": "Shared"},
      "access": {"mode": "grants"},
      "ports": {"wireguard": 52000, "openvpnUDP": 52001, "openvpnTCP": 52002},
      "endpoint": {"host": "vpn.example.com", "ports": {"wireguard": 51820, "openvpnUDP": 1194, "openvpnTCP": 443}},
      "openvpn": {"transports": ["udp", "tcp"], "dataCiphers": ["AES-256-GCM", "CHACHA20-POLY1305", "AES-128-GCM"]}
    }
  }
}
```

For REST, `POST /api/manage-organization/vpn/gateways` takes the fields inside `spec` and `name` at the top level. Omit the manifest wrapper. The gateway needs a Project attachment before members can reach workloads.

## Edit

Use `PATCH /api/manage-organization/vpn/gateways/{gateway}` with the two versions and only the changed fields from `spec` at the top level. In MCP use `apply_manifest` with these arguments, replacing both example versions from the same read.

```json
{
  "vpnOperation": "update",
  "vpnEditVersion": "9327c7c8-03c7-4e51-8088-9136f24cf9ab:3",
  "manifest": {
    "apiVersion": "kube-dc.com/v1",
    "kind": "VPNGateway",
    "metadata": {"name": "team", "namespace": "acme", "resourceVersion": "45762"},
    "spec": {"openvpn": {"dataCiphers": ["AES-128-GCM"], "auth": null}, "mtu": 1200, "mss": 1160}
  }
}
```

- This example limits the cipher to AES-128-GCM for compatible devices. Check all affected clients first. OpenVPN takes the first mutually supported cipher in the server list. Put GCM or ChaCha20-Poly1305 before CBC. For CBC use one matching digest per gateway, SHA256 by default, SHA384 or SHA512. AEAD ciphers authenticate their own data. WireGuard has a fixed suite.
- For custom DNS, choose up to four distinct IPv4 addresses in priority order. Use the site resolvers in `installation.allowedDNSServers`. When `installation.allowPrivateDNSServers` is true, you can also enter RFC1918 IPv4 resolvers outside platform and Project networks. The gateway must reach them on UDP and TCP port 53. For example, if both are offered use `"dnsServers": ["9.9.9.9", "1.1.1.1"]` in the gateway spec. Set `dnsServers` to `null` on update to restore site DNS. The gateway still answers authorized Project names and any configured private console names. A different resolver cannot grant a route to a private console.
- Leave MTU and MSS automatic unless the path needs a cap. Keep MSS at least 40 bytes below MTU. To restore automatic behavior set the specific override to `null` on update. Omitted fields stay unchanged.
- For a conflict, read again, compare settings and review concurrent changes. Never force the update. For a timeout, check the actual state before resubmitting. A gateway can reconnect users while applying changes. Wait for observed generation and Ready.

## Attach and verify

To add just one Project use `POST /api/manage-organization/vpn/gateways/team/attachments` with `{"project":"backend"}`. Check the Project belongs to the Organization, is Ready and has a non-overlapping network. In MCP use `apply_manifest` with the Project’s backing namespace and the gateway name for both fields.

```json
{
  "vpnOperation": "attach",
  "manifest": {
    "apiVersion": "kube-dc.com/v1",
    "kind": "ProjectVPNAttachment",
    "metadata": {"name": "team", "namespace": "acme-backend"},
    "spec": {"gatewayRef": "team"}
  }
}
```

Wait for the attachment to be Ready. Review the [access matrix and grants](https://docs.kube-dc.com/cloud/vpn-management/#read-the-project-access-matrix) for the intended people and groups. For named access use the console or the authorized grant endpoints in the backend VPN reference. Check for any broader group grant.

Clients use `status.endpoint.host` and `ports`. Use **Forward to** or `serviceHost` and `servicePorts` for router destinations. Match engine and transport. In the example forward UDP 51820 to UDP 52000, UDP 1194 to UDP 52001 and TCP 443 to TCP 52002. The router and DNS are managed separately. Test from outside with a current profile. See the [diagram and screenshots](https://docs.kube-dc.com/cloud/vpn-management/#change-connection-settings).
