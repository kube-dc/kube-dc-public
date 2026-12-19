#!/usr/bin/env python3
"""Render, verify or install the OVN database host firewall on one control-plane host."""
import argparse
import ipaddress
import os
from pathlib import Path
import re
import subprocess
import tempfile
import time


def addresses(value):
    ips = {ipaddress.IPv4Address(v.strip()) for v in value.split(",")}
    if any(not ip.is_private or ip.is_unspecified or ip.is_loopback or ip.is_link_local
           or ip.is_multicast or ip.is_reserved for ip in ips):
        raise ValueError("use explicit private node IPs")
    return ips


def rules(servers, nodes, local, interface, system_pods):
    masters, hosts = addresses(servers), addresses(nodes)
    me = ipaddress.IPv4Address(local)
    cidr = ipaddress.IPv4Network(system_pods)
    if not masters <= hosts or me not in masters or not cidr.is_private or cidr.prefixlen < 12:
        raise ValueError("check control-plane membership and the dedicated system pod CIDR")
    if any(ip in cidr for ip in hosts) or cidr.is_loopback or cidr.is_link_local or cidr.is_reserved:
        raise ValueError("unusable or overlapping system network")
    if not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_.-]{0,14}", interface) or interface in ("lo", "ovn0"):
        raise ValueError("use the trusted node-facing interface")
    def peers(allow, ports):
        ips = ", ".join(str(ip) for ip in sorted(allow-{me}))
        if not ips:
            return ""
        return f'    iifname "{interface}" ip saddr {{ {ips} }} tcp dport {{ {ports} }} counter return\n'
    return ('table inet kdc_ovn\nflush table inet kdc_ovn\ntable inet kdc_ovn {\n'
            '  chain input {\n    type filter hook input priority -10; policy accept;\n'
            '    tcp dport { 6641, 6642, 6643, 6644 } jump ovn\n  }\n'
            '  chain ovn {\n    iifname "lo" counter return\n'
            + peers(hosts, "6641, 6642") + peers(masters, "6643, 6644")
            + f'    iifname "ovn0" ip saddr {cidr} tcp dport {{ 6641, 6642 }} counter return\n'
            '    counter drop\n  }\n}\n')


UNIT = """[Unit]
Description=Kube-DC OVN database access
After=nftables.service
Before=rke2-server.service

[Service]
Type=oneshot
RemainAfterExit=true
ExecStart=/usr/sbin/nft -f /etc/kdc-ovn-guard.nft
ExecReload=/usr/sbin/nft -f /etc/kdc-ovn-guard.nft

[Install]
WantedBy=multi-user.target
"""
DEPENDENCY = """[Unit]
Requires=kdc-ovn-guard.service
After=kdc-ovn-guard.service
"""


def write(path, data):
    if path.is_symlink() or path.parent.is_symlink():
        raise ValueError("refusing symlink")
    path.parent.mkdir(exist_ok=True, mode=0o755)
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as f:
        f.write(data)
        f.flush()
        os.fsync(f.fileno())
    os.replace(f.name, path)


def check_membership(nodes, desired, network):
    # Include every live node throughout a rolling expansion. New nodes can
    # be pre-authorized but may not replace an existing address in place.
    seen = set()
    for node in nodes["items"]:
        status = node["status"]
        internal = [ipaddress.ip_address(a["address"]) for a in status["addresses"]
                    if a["type"] == "InternalIP"]
        if (len(internal) != 1 or internal[0].version != 4 or internal[0] in seen
                or internal[0] not in desired or node["metadata"].get("deletionTimestamp")
                or not any(c["type"] == "Ready" and c["status"] == "True" for c in status["conditions"])):
            raise ValueError("unready, missing or unsupported node in OVN guard inventory")
        seen.add(internal[0])
    status = network["status"]
    if (not seen or status.get("observedGeneration") != network["metadata"]["generation"]
            or any(status.get(k) != len(seen) for k in ("desiredNumberScheduled", "numberReady", "updatedNumberScheduled"))
            or status.get("numberMisscheduled", 0)):
        raise ValueError("OVN CNI coverage differs from live node membership")
    return seen


def health(nodes):
    # Local RKE2 credentials stay on this server. Require all OVN database
    # replicas ready, not just a working apiserver load balancer.
    import json
    from http.client import HTTPConnection
    conn = HTTPConnection("127.0.0.1", 10248, timeout=4)
    try:
        conn.request("GET", "/healthz")
        result = conn.getresponse()
        if result.status != 200 or result.read(32).strip() != b"ok":
            raise ValueError("unhealthy local kubelet")
    finally:
        conn.close()
    def read(*args):
        return subprocess.check_output(["/var/lib/rancher/rke2/bin/kubectl",
            "--kubeconfig=/etc/rancher/rke2/rke2.yaml", "--request-timeout=6s",
            "get", *args], timeout=10)
    if read("--raw=/readyz").strip() != b"ok":
        raise ValueError("API not ready")
    deploy = json.loads(read("deployment", "ovn-central", "-n", "kube-system", "-ojson"))
    expected = deploy["spec"].get("replicas", 1)
    if not expected or deploy["status"].get("readyReplicas") != expected:
        raise ValueError("OVN central is not ready")
    return check_membership(json.loads(read("nodes", "-ojson")), addresses(nodes),
                            json.loads(read("daemonset", "kube-ovn-cni", "-n", "kube-system", "-ojson")))


def apply(text, local, interface, install, upgrade=False, nodes=None):
    import json
    def run(*cmd, **kw):
        return subprocess.run(cmd, check=True, **kw)
    entries = json.loads(subprocess.check_output(["ip", "-j", "-4", "addr", "show", "dev", interface]))
    if local not in {a["local"] for item in entries for a in item["addr_info"]}:
        raise ValueError("node IP is not local to the selected interface")
    nft = "/usr/sbin/nft"
    run(nft, "--check", "-f", "-", input=text.encode())
    if not install:
        return
    if os.geteuid() != 0:
        raise ValueError("installation requires host administrator privileges")
    upgrade = upgrade or subprocess.run(["systemctl", "is-active", "--quiet", "rke2-server.service"]).returncode == 0
    if upgrade:
        baseline = health(nodes)
    config = Path("/etc/kdc-ovn-guard.nft")
    unit = Path("/etc/systemd/system/kdc-ovn-guard.service")
    dependency = Path("/etc/systemd/system/rke2-server.service.d/55-kdc-ovn.conf")
    paths = {config: text.encode(), unit: UNIT.encode(), dependency: DEPENDENCY.encode()}
    for path in paths:
        if path.is_symlink() or path.parent.is_symlink():
            raise ValueError("refusing symlink")
    old = {p: p.read_bytes() if p.exists() else None for p in paths}
    table = subprocess.check_output([nft, "list", "tables"], text=True).splitlines()
    if old[unit] not in (None, UNIT.encode()) or old[dependency] not in (None, DEPENDENCY.encode()):
        raise ValueError("existing site-owned unit requires a reviewed migration")
    if not old[unit] and ("table inet kdc_ovn" in table or old[config]):
        raise ValueError("refusing to replace site-owned rules")
    live = "table inet kdc_ovn" in table
    previous = subprocess.check_output([nft, "list", "table", "inet", "kdc_ovn"]) if live else None
    enabled = subprocess.run(["systemctl", "is-enabled", "--quiet", unit.name]).returncode == 0
    try:
        for path, data in paths.items():
            write(path, data)
        run("systemctl", "daemon-reload")
        run("systemctl", "enable", unit.name)
        run("systemctl", "reload-or-restart", unit.name)
        run("systemctl", "is-active", "--quiet", unit.name)
        run(nft, "list", "table", "inet", "kdc_ovn", stdout=subprocess.DEVNULL)
        if upgrade:
            for _ in range(3):
                time.sleep(5)
                if health(nodes) != baseline:
                    raise ValueError("node membership changed while updating host rules")
    except BaseException:
        # Restore the previous live state first, including on first install.
        # A stale unit on disk is not evidence that a table existed.
        try:
            if previous is not None:
                run(nft, "-f", "-", input=b"delete table inet kdc_ovn\n" + previous)
            elif "table inet kdc_ovn" in subprocess.check_output([nft, "list", "tables"], text=True).splitlines():
                run(nft, "delete", "table", "inet", "kdc_ovn")
        finally:
            if old[unit] is None:
                subprocess.run(["systemctl", "stop", unit.name])
            if not enabled:
                subprocess.run(["systemctl", "disable", unit.name])
            for path, data in old.items():
                if data is None:
                    path.unlink(missing_ok=True)
                else:
                    write(path, data)
            run("systemctl", "daemon-reload")
        raise


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("render", "check", "install", "upgrade"))
    parser.add_argument("--site", type=Path, help="Fleet clusters/<site>/cluster-config.env")
    parser.add_argument("--servers")
    parser.add_argument("--system-pods")
    for name in ("nodes", "local", "interface"):
        parser.add_argument("--"+name, required=True)
    a = parser.parse_args()
    if a.site:
        if a.servers or a.system_pods:
            parser.error("use the site or explicit addresses, never both")
        values = {}
        for line in a.site.read_text().splitlines():
            key, _, value = line.partition("=")
            if key in ("KUBE_OVN_MASTER_NODES", "POD_CIDR"):
                if key in values:
                    parser.error("duplicate address key in site")
                values[key] = value.strip()
        a.servers, a.system_pods = values.get("KUBE_OVN_MASTER_NODES"), values.get("POD_CIDR")
    if not a.servers or not a.system_pods:
        parser.error("missing server IPs or system pod CIDR")
    text = rules(a.servers, a.nodes, a.local, a.interface, a.system_pods)
    if a.action == "render":
        print(text, end="")
    else:
        apply(text, a.local, a.interface, a.action in ("install", "upgrade"), a.action == "upgrade", a.nodes)


if __name__ == "__main__":
    main()
