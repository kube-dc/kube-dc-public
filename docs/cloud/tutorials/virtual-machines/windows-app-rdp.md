---
title: Use a Windows app over remote desktop
description: Run a Windows VM on Kube-DC and connect with any RDP client, through a private tunnel from the kube-dc CLI or on a dedicated public IP.
sidebar_position: 152
wrapperClassName: tutorial-page
---

# Use a Windows app over remote desktop

This tutorial is for a Project member who needs a Windows desktop app. After
you read it, you can create a Windows VM and connect to it with an RDP client:
through a private tunnel, or on a public IP.

On kube-dc.cloud, the VM was Running in under a minute. The first logon of a
user took a few minutes more. A FreeRDP client on Linux connected, opened
Notepad with Win+R, and typed a line.

The private tunnel needs no public IP. RDP that is open to the internet
attracts attacks: use the public IP route only when you need it, and delete
the IP when you are done.

## Create the Windows VM

1. In the console, open **Virtual machines** and click **Create virtual machine**.
2. In **Operating system**, select **Windows 11 Enterprise (Golden Image)**.
3. Set 2 vCPU and 8 GiB of memory.
4. Create the VM. For the full steps, see [Create a Windows VM next to your containers](windows-vm-quickstart.md).

![Create virtual machine with Windows 11, 2 vCPU, 8 GiB, and a 75 GiB disk](../../images/tutorials/windows-app-rdp-1-create.jpg)

## Connect through a private tunnel

The `kube-dc` CLI opens a tunnel from your computer to port 3389 of the VM,
through the platform. The VM needs no public IP. You need permission to change
the VM: the Project roles `admin` and `developer` have it.

1. Sign in with `kube-dc login` and select the Project with `kube-dc use`.
2. Open the tunnel. Replace `<project>` and `<vm>` with your names:

   ```bash
   kube-dc rdp vm <project>/<vm> --open
   ```

   `--open` starts the RDP client of your computer: Remote Desktop on Windows,
   Windows App on macOS, or FreeRDP (`xfreerdp3`) on Linux. Without `--open`,
   the command prints a local address such as `127.0.0.1:53012`; connect any
   RDP client to it.
3. Log in as `kube-dc` with the password from **Reveal guest credentials** on
   the VM page. `--show-password` prints it in the terminal.
4. Press Ctrl+C to close the tunnel.

Check `kube-dc rdp vm --help` for support in your installed CLI. If the
provider has disabled private RDP access, use the browser console or ask
the provider about your access options. The remaining setup and cleanup
steps for a public IP only apply if you choose to publish RDP.

## Publish RDP on a public IP

Use this route when a client cannot run the `kube-dc` CLI. To publish RDP, create a dedicated public `EIp` and a `LoadBalancer` Service
bound to it with `service.nlb.kube-dc.com/bind-on-eip`. The Service forwards a
port of your choice to port 3389 of the VM.

1. Save this manifest as `rdp.yaml`:

   ```yaml
   apiVersion: kube-dc.com/v1
   kind: EIp
   metadata: {name: reels-win-eip}
   spec: {externalNetworkType: public}
   ---
   apiVersion: v1
   kind: Service
   metadata:
     name: reels-win-rdp
     annotations:
       service.nlb.kube-dc.com/bind-on-eip: reels-win-eip
   spec:
     type: LoadBalancer
     selector: {vm.kubevirt.io/name: reels-win}
     ports: [{name: rdp, port: 13389, targetPort: 3389}]
   ```

   In the selector, `reels-win` is the name of the VM.

2. Apply the manifest and read the public address:

   ```bash
   kubectl apply -f rdp.yaml
   kubectl get svc reels-win-rdp -o jsonpath='{.status.loadBalancer.ingress[0].ip}'
   ```

![The EIp and the LoadBalancer Service are created](../../images/tutorials/windows-app-rdp-2-eip-service.jpg)

## Connect

1. On the **Summary** tab of the VM, click **Reveal guest credentials**.
2. Connect with any RDP client, such as Remote Desktop on Windows, Windows App on macOS, or FreeRDP. With FreeRDP, run:

   ```bash
   xfreerdp3 /v:<ip>:13389 /u:kube-dc /cert:ignore
   ```

   Replace `<ip>` with the public address from the Service. In other clients, connect to `<ip>:13389`.

![Notepad is open in the RDP session with the typed line](../../images/tutorials/windows-app-rdp-3-notepad.jpg)

## Exposure and cost

Keep these points in mind:

- **Projects with cloud egress**: these Projects have an internal shared gateway address. The annotation `bind-on-default-gw-eip` is not reachable from the internet, so use a dedicated public EIP.
- **Cost**: a public IPv4 costs €0.0027 per hour pay as you go, or is included in a pool. Prices as of November 2026.
- **Exposure**: use a non-standard port and strong credentials, and delete the EIP when you are done. The private tunnel and the **Console** tab in the browser need no public IP.
- **First logon**: the first logon of a Windows profile can last several minutes.

## Clean up

1. Delete the Service and the EIP:

   ```bash
   kubectl delete svc reels-win-rdp; kubectl delete eip reels-win-eip
   ```

2. In the console, delete the VM and its root disk.

## Related tutorials

- [Create a Windows VM next to your containers](windows-vm-quickstart.md)
- [Create a Windows Server VM](windows-server-vm.md)
- [Open a non-HTTP port on a public address](../networking/load-balancer-tcp-port.md)
- [Open the VNC console of a VM](vm-vnc-console.md)
- [Public and floating IPs](../../public-floating-ips.md)
