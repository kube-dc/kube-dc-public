# Connect a team to private Projects

Choose one of the following gateway configurations for an Organization. Before
you start, ask the provider to [enable VPN](https://docs.kube-dc.com/platform/installation-vpn)
and confirm that it offers the clients and address type you need.

| Gateway | Apply first | Then apply |
| --- | --- | --- |
| Shared with WireGuard | [Create the dev gateway](01-gateway.yaml) | [Attach the backend Project](02-attachment.yaml). Members with the admin or developer role can reach that Project. |
| Dedicated with WireGuard and OpenVPN | [Create the prod gateway](03-gateway-dedicated-openvpn.yaml) | [Attach backend and grant access](04-grant.yaml). This example gives one group the whole Project and one person two targets. |

## Adapt the examples

1. Replace `acme`, the Project namespaces and the gateway references. For the Dedicated example, choose an address Project in the same Organization. That choice alone gives nobody access to workloads in the address Project.
2. For named grants, replace the group ID, member subject, membership generation, expiry, Service and address block. Keep only the grants you intend to issue. The recipients must be active Project members. Grants combine, so a group grant to the whole Project can give a person more access than their individual grant.
3. Apply the gateway as an Organization administrator or through a [configured GitOps writer](https://docs.kube-dc.com/platform/vpn#gitops). Apply the Project attachment and any grants, then verify the gateway and attachment are ready.
4. To add another Project, create a separate attachment with the same gateway name in that Project's namespace. Use distinct Project ranges. For a gateway with named grants, grant access in each Project separately.
5. [Check the access matrix](https://docs.kube-dc.com/cloud/vpn-management#read-the-project-access-matrix). Have each person [register their own device](https://docs.kube-dc.com/cloud/vpn), then test both an allowed destination and one outside their grant. Keep profiles and private keys out of Git.

## Who can change access

Organization administrators manage gateways, attachments and grants.
[Delegated Project administrators](https://docs.kube-dc.com/cloud/vpn-management#for-project-administrators)
can manage grants in their own attached Project on gateways that delegate this
permission. They cannot attach Projects or change gateway settings.

The gateway's client types and exposure type are fixed at creation. An
attachment must have the gateway's name and cannot be edited. A grant names
exactly one person or group. To change the recipient, replace the grant.
