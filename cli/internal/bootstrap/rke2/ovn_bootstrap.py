"""Extend the installer-owned guard during a fresh, sequential CLI bootstrap.

The CLI embeds this after the unchanged OVN helper. The regular upgrade
path remains mandatory once Fleet or the network controller exists.
"""
import fcntl
import json


def bootstrap_membership():
    def read(*args):
        return subprocess.check_output(["/var/lib/rancher/rke2/bin/kubectl",
            "--kubeconfig=/etc/rancher/rke2/rke2.yaml", "--request-timeout=6s",
            "get", *args], timeout=10).strip()
    if read("--raw=/readyz") != b"ok":
        raise ValueError("bootstrap API is not ready")
    for kind, name, ns in (("configmap", "cluster-config", "flux-system"),
                           ("daemonset", "kube-ovn-cni", "kube-system"),
                           ("deployment", "ovn-central", "kube-system")):
        if read(kind, name, "-n", ns, "--ignore-not-found", "-o", "name"):
            raise ValueError("use the live OVN upgrade path")
    hosts, masters = set(), set()
    for item in json.loads(read("nodes", "-ojson"))["items"]:
        status, meta = item["status"], item["metadata"]
        ips = [a["address"] for a in status["addresses"] if a["type"] == "InternalIP"]
        if (len(ips) != 1 or ips[0] in hosts or meta.get("deletionTimestamp") or
                not any(c["type"] == "Ready" and c["status"] == "False" and
                        "NetworkPluginNotReady" in c.get("message", "") for c in status["conditions"])):
            raise ValueError("expected bootstrap nodes waiting for CNI")
        hosts.add(ips[0])
        if "node-role.kubernetes.io/control-plane" in meta.get("labels", {}):
            masters.add(ips[0])
    if not masters:
        raise ValueError("empty bootstrap inventory")
    return masters, hosts


def extend_bootstrap_guard(args):
    from pathlib import Path
    config = Path("/etc/kdc-ovn-guard.nft")
    unit = Path("/etc/systemd/system/kdc-ovn-guard.service")
    dependency = Path("/etc/systemd/system/rke2-server.service.d/55-kdc-ovn.conf")
    if (any(p.is_symlink() for p in (config, unit, dependency)) or
            unit.read_bytes() != UNIT.encode() or dependency.read_bytes() != DEPENDENCY.encode()):
        raise ValueError("refusing to update an unmanaged OVN guard")
    current = config.read_bytes()
    target = rules(args.servers, args.nodes, args.local, args.interface, args.system_pods).encode()
    if current == target:
        return
    masters, hosts = bootstrap_membership()
    if args.local not in masters:
        raise ValueError("bootstrap control plane changed")
    desired_nodes = set(args.nodes.split(","))
    desired_servers = set(args.servers.split(","))
    def render(servers, nodes):
        return rules(",".join(servers), ",".join(nodes), args.local,
                     args.interface, args.system_pods).encode()
    if args.joining:
        if (args.joining in hosts or desired_nodes != hosts | {args.joining} or
                desired_servers not in (masters, masters | {args.joining})):
            raise ValueError("bootstrap inventory changed")
        expected = [render(masters, hosts)]
    else:
        # A failed join may have preauthorized an address before a Node
        # existed. Only revoke that exact, now absent, server or worker.
        if desired_nodes != hosts or desired_servers != masters:
            raise ValueError("bootstrap inventory changed")
        expected = []
        for value in args.revoking.split(","):
            ip = ipaddress.ip_address(value)
            if str(ip) in hosts:
                raise ValueError("cannot revoke a registered node")
            if ip.version == 4 and ip.is_private:
                previous = hosts | {str(ip)}
                expected.extend([render(masters, previous), render(masters | {str(ip)}, previous)])
    if current not in expected:
        raise ValueError("OVN guard differs from the original bootstrap membership")
    # Use the same reviewed validation and atomic file writer as the OVN
    # installer. Change just one member. Never replace a live CNI.
    apply(target.decode(), args.local, args.interface, False)
    subprocess.run(["systemctl", "is-active", "--quiet", unit.name], check=True)
    subprocess.run(["/usr/sbin/nft", "list", "table", "inet", "kdc_ovn"],
                   check=True, stdout=subprocess.DEVNULL)
    if not args.commit:
        return
    try:
        write(config, target)
        subprocess.run(["systemctl", "reload", unit.name], check=True)
        if bootstrap_membership() != (masters, hosts):
            raise ValueError("bootstrap membership changed during OVN update")
    except BaseException:
        write(config, current)
        subprocess.run(["systemctl", "reload", unit.name], check=True)
        raise


def bootstrap_main():
    parser = argparse.ArgumentParser()
    for name in ("local", "interface", "servers", "nodes", "system-pods"):
        parser.add_argument("--" + name, required=True)
    change = parser.add_mutually_exclusive_group(required=True)
    change.add_argument("--joining")
    change.add_argument("--revoking")
    parser.add_argument("--commit", action="store_true")
    with open("/run/kube-dc-host-firewall.lock", "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        extend_bootstrap_guard(parser.parse_args())
