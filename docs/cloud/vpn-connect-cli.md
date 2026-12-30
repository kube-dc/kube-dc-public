# Connect to the VPN with the kube-dc CLI

On Linux and Windows, `kube-dc vpn connect` connects your computer to a VPN gateway by itself. You don't download a profile or install a WireGuard app. The connection lasts until you press Ctrl+C, and its private key is never written to disk.

`kube-dc vpn check` tells you what works on your computer and what is in the way.

| System | `vpn connect` and `vpn check` |
| --- | --- |
| Linux with systemd | Yes. Project names also need systemd-resolved. Without it, connect by IP address. |
| Windows (x64 and Arm) | Yes |
| macOS and other systems | Not yet. [Use a profile](vpn.md#download-a-profile) with the WireGuard or OpenVPN app. |

The gateway must offer WireGuard. For a gateway with OpenVPN only, use a profile.

## Set up your computer once

1. [Install the CLI and sign in](cli-kubeconfig.md) to your Organization. Run `kube-dc vpn connect --help` to confirm that your CLI has the command.
2. Install the VPN service. It's a small part of the CLI that creates the network interface, which needs administrator rights. Everything else runs as you.

   On Linux:

   ```bash
   sudo kube-dc vpn service install
   ```

   On Windows, download Wintun 0.14.1 from [wintun.net](https://www.wintun.net) and copy the `wintun.dll` for your processor to the folder that contains `kube-dc.exe`. Then run this command and approve the Windows prompt:

   ```powershell
   kube-dc vpn service install
   ```

3. Check the result with `kube-dc vpn service status`.

After you update the CLI, run `kube-dc vpn service status` again. If it reports another version, repeat the installation. To remove the service, run `kube-dc vpn service uninstall`, with `sudo` on Linux.

## Connect

```bash
kube-dc vpn connect
```

If you can use more than one gateway, name one. `kube-dc vpn gateways` lists them with the Projects each one reaches.

```bash
kube-dc vpn connect team
```

When the connection is ready, the command prints the Projects you can reach. Leave it running and work in another terminal. A sleeping gateway can take a few minutes to start.

- Only Project and Service addresses and Project names go through the VPN. Your other traffic keeps its usual path.
- Being connected doesn't sign you in to anything. The [same access rules](vpn.md#what-you-can-reach) apply as with a profile.
- Your computer appears under **Account → VPN → Your devices** while you're connected and counts toward your device limit. Use `--name` to choose its name.
- You can have one connection at a time on a computer. You must be signed in at that computer, not from another one over SSH.

### Disconnect

Press Ctrl+C. The command closes the tunnel and revokes the device. If it can't reach Kube-DC at that moment, the next `kube-dc vpn connect` revokes the old device, or it expires by itself.

### When the connection is interrupted

The command reconnects by itself after your computer sleeps, changes networks or loses its connection. It also keeps trying when Kube-DC is briefly unavailable, for example when it answers with a server error (5xx). It waits 2 seconds at first and up to a minute between attempts.

This applies once you have been connected. If the first attempt fails, the command ends and prints the reason. It also ends when trying again can't help, for example when your sign-in has ended or an administrator has removed your access.

## Check your computer

```bash
kube-dc vpn check
```

You can run it with the VPN on or off, and it needs no administrator rights. Run it while you're connected to test the gateway's answers and Project names too. Add a gateway name if you can use more than one.

Each line starts with `ok`, `PROBLEM` or `-`. A dash means that the check can't be made yet, for example because the VPN is off. The next line says what to do. The command exits with code 1 if it finds a problem.

| What it checks | If it reports a problem |
| --- | --- |
| **VPN service** | Install the service, or install it again if it belongs to another CLI version. The VPN is also refused if you're signed in from another computer, for example over SSH. |
| **Sign-in** | Sign in again with `kube-dc login`. If Kube-DC can't be reached, check your internet connection. |
| **Gateway** | You may have no access to its Projects, it may offer no WireGuard, or it may still be starting. Wait a few minutes, then ask your Organization administrator. |
| **Connection** | The VPN is on, but the gateway no longer answers. Try another network, because yours may block UDP. |
| **Gateway answers** | The tunnel is up but nothing comes back through it. Wait a minute or reconnect. If that doesn't help, your network may block UDP. |
| **Project names** | Names don't resolve through the VPN. Another VPN or program may have changed the DNS settings, or your computer can't use a separate DNS server for some names. Use IP addresses in the meantime. |
| **Addresses** | Your local network uses the same addresses as a Project. Your computer keeps the local ones, so that Project isn't reachable from here. Use another network. |
| **Other connections** | Another VPN takes the same addresses. Turn it off or change its routes. |

The report contains no keys or tokens. It mentions your other networks only where they conflict with the VPN, so you can send it to support.

## Use it in scripts

Both commands accept `-o json`. `kube-dc vpn check -o json` prints one report. `kube-dc vpn connect -o json` prints one JSON object per line for each change, and disconnects when its standard input closes. Keep standard input open for as long as you need the connection.

The `state` field is `registering`, `waking`, `connecting`, `connected`, `reconnecting`, `disconnected` or `failed`. After `failed`, `error.code` and `error.message` give the reason and the exit code is 1.

## Related pages

- [Reach your Projects through VPN](vpn.md)
- [Manage VPN gateways and access](vpn-management.md)
