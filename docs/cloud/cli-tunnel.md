# Open a Project port on your computer

`kube-dc tunnel` opens a TCP port of a Service or virtual machine on your own computer. Use it to reach a private database with your usual client, open an internal web page or connect over SSH. You don't need a public IP, a VPN gateway or administrator rights.

Run `kube-dc tunnel --help` to confirm that your [CLI](cli-kubeconfig.md) has the command.

## Who can use it

You need the **developer** or **admin** role in the Project, because the tunnel runs as a small Pod that Kube-DC creates in the Project on your behalf. That Pod counts toward the Project's quota and leaves about five minutes after your last connection closes.

## Open a port

Name the Project, the target and its port:

```bash
kube-dc tunnel web/svc/pg-1 5432
```

While the command runs, `127.0.0.1:5432` on your computer is port 5432 of the Service `pg-1` in the Project `web`. In another terminal:

```bash
psql "host=127.0.0.1 port=5432 user=app dbname=app sslmode=require"
```

To see what a Project has, run `kube-dc tunnel list web`. Without a name, `kube-dc tunnel list` prints your Projects.

The first connection takes a few seconds longer, because the Pod starts then. Press Ctrl+C to close the port.

| To reach | Write |
| --- | --- |
| A Service | `<project>/svc/<name> <port>` |
| A virtual machine | `<project>/vm/<name> <port>` |
| A port under another local number | `<local port>:<port>`, such as `8080:80` |
| Several targets at once | One after another: `kube-dc tunnel web/svc/pg-1 5432 web/vm/build 8080:80 2222:22` |

The command uses the Organization of your current context. The Project in the target can be any of its Projects that you can use.

## Use SSH without a local port

`kube-dc tunnel stdio` connects SSH directly to a machine:

```bash
ssh -o ProxyCommand="kube-dc tunnel stdio web/vm/build 22" ubuntu@build
```

To use plain `ssh build`, `scp` and your editor's remote mode, add it to `~/.ssh/config`:

```
Host build
  User ubuntu
  ProxyCommand kube-dc tunnel stdio web/vm/build 22
```

The machine must accept your SSH key. For access without a key of your own, [use managed SSH](managed-vm-ssh.md).

## What to know

- The port is open on `127.0.0.1` only, so other computers can't use it. Every program on your computer can, also programs of its other users.
- The connection from your computer to the Project is encrypted. Inside the Project it's like any other connection there, so use TLS for a database, as you would from an application.
- A tunnel carries TCP. For UDP, or to use Project addresses and names, use the [VPN](vpn.md).
- You can have 32 connections open in a Project. A connection lasts up to 12 hours.
- If a connection is cut, the port stays open and the next connection works. If you lose your access to the Project, open connections close within seconds.

## If it doesn't work

The command prints the reason for each connection that fails.

| Message | What to do |
| --- | --- |
| Port … of this computer is in use | Choose another local port, such as `15432:5432`. |
| … has no TCP port … | Use one of the Service's ports that the message lists. |
| … does not exist | Check the name. The target needs the Project's name, not its namespace. |
| You have no access to … | Check the Project's name, or ask your Organization administrator for a role in it. |
| The target refused the connection | Nothing listens on that port. Check that the application runs. |
| Nothing behind this Service is ready | Check the Service's Pods. |
| This virtual machine was replaced | Start the command again. |
| The access tunnel is switched off for this Project | An Organization administrator turned it off. |

If the message comes from Kubernetes and mentions a quota, the Project has no room for the tunnel's Pod.

## Turn it off for a Project

An Organization administrator can turn tunnels off for a Project. Open connections close within seconds.

```bash
kubectl annotate project web -n acme kube-dc.com/access-tunnel=off
```

Here `acme` is the Organization and `web` the Project. To turn tunnels on again, remove the annotation with `kube-dc.com/access-tunnel-`.

This closes a convenience, not a security boundary: people who can run Pods in the Project can still reach its Services from them.

## Use it in scripts

With `-o json` the command prints one JSON object per line for each change and ends when its standard input closes. The `state` field is `listening`, `ended` or `failed`, and each entry of `forwards` has the `address` to connect to and the `error` of its last failed connection. After `failed`, `error.code` and `error.message` give the reason and the exit code is 1.

## Related pages

- [CLI, console, and IDE access](cli-kubeconfig.md)
- [Reach your Projects through VPN](vpn.md)
- [Service exposure guide](service-exposure.md)
