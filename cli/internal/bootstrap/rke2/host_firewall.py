#!/usr/bin/env python3
"""Kube-DC host firewall. Run on the host as root, using only the standard library."""
import argparse
from concurrent.futures import ThreadPoolExecutor
import fcntl
import ipaddress as ip
import json
import os
from pathlib import Path
import re
import socket
import shutil
import subprocess
import tempfile
import time

ROOT = Path("/etc/kube-dc")
RULES = ROOT / "host-firewall.nft"
STATE = ROOT / "host-firewall.json"
OFF = ROOT / "host-firewall.off"
FAILED = ROOT / "host-firewall.failed"
JOINING = ROOT / "host-firewall.joining"
UNIT = Path("/etc/systemd/system/kube-dc-host-firewall.service")
PENDING = ROOT / "host-firewall.pending"
UNDO = ROOT / "host-firewall.undo"
TIMER = "kube-dc-host-firewall-undo"
NFT = "/usr/sbin/nft"
SERVICE = """[Unit]
Description=Kube-DC host firewall
After=nftables.service
Before=rke2-server.service rke2-agent.service
ConditionPathExists=!/etc/kube-dc/host-firewall.off

[Service]
Type=oneshot
RemainAfterExit=true
ExecStart=/usr/sbin/nft -f /etc/kube-dc/host-firewall.nft

[Install]
WantedBy=multi-user.target
"""
PRIVATE = tuple(map(ip.ip_network, ("10.0.0.0/8", "192.168.0.0/16", "172.16.0.0/12", "fc00::/7")))
RESET = "add table inet kdc_host\ndelete table inet kdc_host\n"


def private(net):
    return any(net.version == p.version and net.subnet_of(p) for p in PRIVATE)


def split(value):
    if not value:
        return []
    parts = [s.strip() for s in value.split(",")]
    if not all(parts):
        raise ValueError("empty list item")
    return parts


def address(value):
    obj = ip.ip_address(value)
    if "%" in value or obj.is_multicast or obj.is_loopback or obj.is_unspecified or obj.is_link_local:
        raise ValueError("invalid node address")
    return str(obj)


def networks(value):
    result = []
    for item in split(value):
        if "%" in item:
            raise ValueError("scoped address not supported")
        result.append(ip.ip_network(item))
    return result


def ports(value):
    nums = set()
    for item in split(value):
        if not re.fullmatch("[0-9]{1,5}", item) or not 1 <= int(item) <= 65535:
            raise ValueError("invalid port")
        nums.add(int(item))
    return nums


def group(items):
    return "{ " + ", ".join(map(str, sorted(items))) + " }"


def render(cfg):
    mode = cfg["mode"]
    if mode not in ("observe", "enforce"):
        raise ValueError("expected observe or enforce")
    devices = set(split(cfg["interfaces"]))
    if not devices or any(not re.fullmatch("[a-zA-Z0-9][a-zA-Z0-9_.-]{0,14}", d) or d == "lo" for d in devices):
        raise ValueError("invalid node interface")
    interfaces = group('"' + d + '"' for d in devices | {"ovn0"})
    trusted = networks(cfg.get("trusted"))
    if cfg.get("confirm") != "yes" and any(n.prefixlen < n.max_prefixlen and not private(n) for n in trusted):
        raise ValueError("confirm broad public trust with HOST_FIREWALL_CONFIRM_PUBLIC=yes")
    system = networks(cfg.get("pods")) + networks(cfg.get("join"))
    if any(not private(n) or n.prefixlen < (12 if n.version == 4 else 48) for n in system):
        raise ValueError("use dedicated private system pod and join networks")
    for key in ("ssh", "api"):
        if any(n.is_multicast or n.is_loopback or n.is_link_local for n in networks(cfg.get(key))):
            raise ValueError("invalid management prefix")
    nodes = [ip.ip_network(address(a)) for a in split(cfg.get("nodes"))]
    if not nodes or any(a.overlaps(b) for a in nodes for b in system):
        raise ValueError("missing nodes or overlap with system networks")
    lines = [RESET.rstrip(), "table inet kdc_host {",
             "  counter denied { }", "  counter trusted_denied { }"]
    peers = {ip.ip_network(address(a)) for a in split(cfg.get("peers"))}
    if not peers.issubset(nodes):
        raise ValueError("unregistered firewall peer")
    if peers:
        lines.append("  counter peer_inbound { }")
    lines.append("  counter geneve_denied { }")
    for v in (4, 6):
        if mode == "observe":
            lines.append(f"  set observed{v} {{ type ipv{v}_addr . inet_proto . inet_service; "
                         "flags dynamic,timeout; timeout 24h; size 4096; }")
        nets = [n for n in trusted + system + nodes if n.version == v]
        elems = " elements = " + group(ip.collapse_addresses(nets)) + ";" if nets else ""
        lines.append(f"  set trusted{v} {{ type ipv{v}_addr; flags interval;{elems} }}")
    lines += ["  chain nodeports {", "    type filter hook prerouting priority -120; policy accept;",
              "    fib daddr type local ct state new meta l4proto { tcp, udp } th dport 30000-32767 jump public",
              "  }", "  chain input {", "    type filter hook input priority -10; policy accept;",
              "    udp dport 6081 ct state untracked jump public",
              "    ct state new meta l4proto { tcp, udp } jump public", "  }", "  chain public {",
              '    iifname "lo" return', "    udp sport 67 udp dport 68 return",
              "    udp sport 547 udp dport 546 return"]
    # Count only a new inbound handshake from a registered remote peer
    # on an approved interface. This rule never grants access by itself.
    for version, proto in ((4, "ip"), (6, "ip6")):
        sources = [p.network_address for p in peers if p.version == version]
        if sources:
            lines.append(f"    {proto} saddr {group(sources)} iifname {interfaces} tcp dport 10250 "
                         "tcp flags & (syn | ack) == syn counter name peer_inbound")
    tcp = ports(cfg.get("tcp")) | {80, 443}
    for key, port in (("ssh", 22), ("api", 6443)):
        restricted = networks(cfg.get(key))
        if not restricted:
            tcp.add(port)
        else:
            tcp.discard(port)
            for net in restricted:
                proto = "ip" if net.version == 4 else "ip6"
                lines.append(f"    {proto} saddr {net} tcp dport {port} return")
    lines.append(f"    tcp dport {group(tcp)} return")
    udp = ports(cfg.get("udp"))
    if udp:
        lines.append(f"    udp dport {group(udp)} return")
    for proto, name in (("ip", "trusted4"), ("ip6", "trusted6")):
        lines.append(f"    {proto} saddr @{name} iifname {interfaces} return")
        lines.append(f"    {proto} saddr @{name} counter name trusted_denied")
    lines.append("    udp dport 6081 counter name geneve_denied")
    if mode == "observe":
        # Bounded per-family evidence survives rate limiting. These sets
        # are diagnostic only and never participate in a verdict.
        for proto, name in (("ip", "observed4"), ("ip6", "observed6")):
            lines.append(f"    update @{name} {{ {proto} saddr . meta l4proto . th dport }}")
        lines += ["    counter name denied", '    limit rate 5/minute burst 10 packets log prefix "kdc_host observe "']
    else:
        lines.append("    counter name denied drop")
    return "\n".join(lines + ["  }", "}", ""])


def run(*args, data=None, check=True):
    return subprocess.run(args, input=data, text=True, capture_output=True, check=check, timeout=25)


def write(path, data):
    if path.is_symlink() or path.parent.is_symlink():
        raise ValueError("unexpected symlink")
    with tempfile.NamedTemporaryFile(dir=path.parent, mode="w", delete=False) as f:
        f.write(data)
        f.flush()
        os.fsync(f.fileno())
    os.replace(f.name, path)


def live():
    if "table inet kdc_host" not in run(NFT, "list", "tables").stdout.splitlines():
        return ""
    text = run(NFT, "-s", "list", "table", "inet", "kdc_host").stdout
    # nft -s omits counters but still prints dynamic elements. Exclude only
    # the diagnostic contents from drift comparison and the undo script.
    # Retain every declaration and all of the static trust sets.
    return re.sub(r"(?m)(^[ \t]*set observed[46] \{[^{}]*?)^[ \t]*elements = \{[^{}]*\}\n", r"\1", text)


def active():
    if not STATE.exists() or not RULES.exists() or not UNIT.exists() or OFF.exists() or PENDING.exists():
        return "disabled"
    state = json.loads(STATE.read_text())
    if (UNIT.read_text() == SERVICE and RULES.read_text() == render(state["config"])
            and live() == state["live"] and run("systemctl", "is-enabled", "--quiet", UNIT.name, check=False).returncode == 0):
        return state["config"]["mode"]
    return "drift"


def inventory(previous, items, now):
    """Retain addresses of a surviving Node, even on a partial status update."""
    if not items:
        raise ValueError("empty inventory")
    records = dict(previous)
    names = set()
    for item in items:
        name = item["name"]
        names.add(name)
        ips = {address(a) for a in item["addresses"]}
        if not ips or not name:
            raise ValueError("incomplete inventory")
        records[name] = {"ips": sorted(ips | set(previous.get(name, {}).get("ips", [])))}
    for name in previous.keys() - names:
        since = previous[name].get("absent", now)
        if now - since >= 3600:
            del records[name]
        else:
            records[name] = dict(previous[name], absent=since)
    return records


def local_config(cfg):
    entries = json.loads(run("ip", "-j", "addr", "show", "up").stdout)
    hosts, devices = set(), set()
    for iface in entries:
        # iproute2 keeps an empty JSON object for some filtered down links.
        if iface == {}:
            continue
        name = iface["ifname"]
        if name == "lo" or name.startswith(("veth", "cali", "cni", "docker", "kube-ipvs", "ovn", "genev", "flannel")):
            continue
        for a in iface.get("addr_info", []):
            if a["scope"] != "global":
                continue
            hosts.add(address(a["local"]))
            devices.add(name)
            if a["local"] == cfg.get("local"):
                net = ip.ip_network(a["local"] + "/" + str(a["prefixlen"]), strict=False)
                if cfg.get("trusted") == "auto":
                    cfg["trusted"] = str(net) if private(net) else ""
    if cfg.get("local") and cfg["local"] not in hosts:
        raise ValueError("node address must be local")
    cfg["interfaces"] = cfg.get("interfaces") or ",".join(sorted(devices))
    known = set(split(cfg.get("nodes")))
    # Install and sync agree on the remote peer set for a complete plan.
    # Local secondary addresses are inventory, never inbound witnesses.
    cfg.setdefault("peers", ",".join(sorted(known - hosts)))
    cfg["nodes"] = ",".join(sorted(hosts | known))
    return cfg


def restore_files(state):
    for path in (UNIT, RULES, STATE):
        old = state["previous"][path.name]
        if old is None:
            path.unlink(missing_ok=True)
        else:
            write(path, old)


def rollback(*, interrupted=False):
    if not PENDING.exists():
        return
    state = json.loads(PENDING.read_text())
    run(NFT, "-f", str(UNDO))
    # A new sync under the host lock can recover an interrupted rollout.
    # An explicit failure or an expired safety timer still needs review.
    if not interrupted or not state.get("staged"):
        FAILED.touch()
    restore_files(state)
    if state["config"]["mode"] == "enforce":
        run("systemctl", "stop", TIMER + ".timer", check=False)
    run("systemctl", "daemon-reload", check=False)
    PENDING.unlink()


def confirm():
    state = json.loads(PENDING.read_text())
    if not state["live"] or OFF.exists() or FAILED.exists() or live() != state["live"]:
        raise ValueError("rules changed during verification")
    write(RULES, render(state["config"]))
    write(UNIT, SERVICE)
    run("systemctl", "daemon-reload")
    run("systemctl", "enable", UNIT.name)
    write(STATE, json.dumps({"config": state["config"], "live": state["live"]}, sort_keys=True))
    if state["config"]["mode"] == "enforce":
        run("systemctl", "stop", TIMER + ".timer")
    PENDING.unlink()
    UNDO.unlink(missing_ok=True)


def health(targets):
    for host, port in targets:
        for attempt in range(2):
            try:
                with socket.create_connection((address(host) if host != "127.0.0.1" else host, port), timeout=3):
                    break
            except OSError:
                if attempt:
                    raise
                time.sleep(1)


def service_health(targets, before=False):
    """Check independent ports concurrently within the reconciler timeout."""
    alternatives = {10248: ["127.0.0.1"]}
    for host, port in targets:
        # Remote kubelet ingress is verified by the new table after apply.
        if port != 10250 or before:
            alternatives.setdefault(port, []).append(address(host))
    deadline = time.monotonic() + 8

    def reachable(item):
        port, hosts = item
        # Try other members before retrying a failed connection. Even a
        # whole unavailable network must not consume the rollback window.
        for attempt in range(2):
            if attempt:
                time.sleep(1)
            for host in hosts:
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    break
                try:
                    with socket.create_connection((host, port), timeout=min(1, remaining)):
                        return
                except OSError:
                    continue
        raise ConnectionError(f"no reachable member for port {port}")

    with ThreadPoolExecutor(max_workers=8) as pool:
        list(pool.map(reachable, alternatives.items()))


def counters():
    return json.loads(run(NFT, "-j", "list", "counters", "table", "inet", "kdc_host").stdout)["nftables"]


def wait_for_peer(peers=(), timeout=45):
    # Replacing the table reset the counter. Established connections and
    # probes originating on this node cannot satisfy this check.
    deadline = time.monotonic() + timeout
    while True:
        counts = {c["name"]: c["packets"] for row in counters() if (c := row.get("counter"))}
        if counts.get("trusted_denied"):
            raise ValueError("trusted traffic denied during verification")
        # Untrusted Geneve is evidence for rollout review. Background
        # Internet traffic must not latch an otherwise healthy host.
        if counts.get("peer_inbound"):
            return
        if time.monotonic() >= deadline:
            raise TimeoutError("no inbound kubelet probe from a trusted peer")
        # A concurrent membership refresh can put every host in the
        # verification window at once. Keep helping peers while waiting.
        probe_peers(peers)
        time.sleep(2)


def probe_peers(peers):
    # Other nodes may be waiting for inbound verification. Only the node
    # changing policy should roll back when a peer cannot be reached.
    deadline = time.monotonic() + 2

    def probe(peer):
        if time.monotonic() < deadline:
            try:
                with socket.create_connection((peer, 10250), timeout=0.5):
                    pass
            except OSError:
                pass

    if peers:
        with ThreadPoolExecutor(max_workers=16) as pool:
            list(pool.map(probe, peers))


def known_input_rules(family, table, chain, rules):
    """Recognize only platform jumps and exact compatibility rules.

    nft JSON represents xtables ipset matches as opaque xt expressions.
    Ask the nft backend for its full spelling and require a 1:1 match.
    Never accept arbitrary verdicts based on a comment or a table name.
    """
    prefixes = ("KUBE-", "OVN-", "CNI-", "KUBE_", "cali-", "FLANNEL-")
    def platform_jump(rule):
        expr = rule.get("expr", [])
        return bool(expr and expr[-1].get("jump", {}).get("target", "").startswith(prefixes))
    if all(platform_jump(rule) for rule in rules):
        return True
    if (table, chain) not in (("filter", "INPUT"), ("nat", "PREROUTING")):
        return False
    cmd = "iptables-nft" if family == "ip" else "ip6tables-nft"
    lines = run(cmd, "-t", table, "-S", chain).stdout.splitlines()
    if len(lines) != len(rules) + 1 or lines[0] != f"-P {chain} ACCEPT":
        return False
    sets = "ovn40" if family == "ip" else "ovn60"
    allowed = {f"-A INPUT -m set --match-set {sets}{name} {direction} -j ACCEPT"
               for name in ("services", "subnets") for direction in ("src", "dst")}
    if any(line in allowed for line in lines):
        allowed.add("-A INPUT -p udp -m udp --dport 6081 -j ACCEPT")
    allowed.add("-A PREROUTING -m addrtype --dst-type LOCAL -j DOCKER")
    return all(platform_jump(rule) or line in allowed for rule, line in zip(rules, lines[1:]))


def guard_existing():
    if run("systemctl", "is-active", "--quiet", "firewalld", check=False).returncode == 0:
        raise ValueError("firewalld already active")
    # Ubuntu starts ufw.service even when the policy is disabled. Read its
    # actual state and fail closed on an unavailable or ambiguous answer.
    ufw = shutil.which("ufw")
    if ufw:
        status = run("env", "LC_ALL=C", ufw, "status").stdout.splitlines()
        if status[:1] != ["Status: inactive"]:
            raise ValueError("ufw active or state unknown")
    elif run("systemctl", "is-active", "--quiet", "ufw", check=False).returncode == 0:
        raise ValueError("ufw service active but state unavailable")
    for line in run(NFT, "list", "tables").stdout.splitlines():
        _, family, name = line.split()
        if name in {"kdc_ovn", "kdc_public_guard", "kube-proxy", "kube-ovn"}:
            continue
        if family in {"ip", "ip6"} and name in {"filter", "nat", "raw", "mangle"}:
            # kube-proxy and CNI may use iptables-nft. A hand-written
            # input policy, including one in a standard table, needs review.
            entries = json.loads(run(NFT, "-j", "list", "table", family, name).stdout)["nftables"]
            if any(obj.get("chain", {}).get("policy") == "drop" for obj in entries):
                raise ValueError("review existing host policy")
            for chain in ("INPUT", "PREROUTING"):
                rules = [obj["rule"] for obj in entries if obj.get("rule", {}).get("chain") == chain]
                if not known_input_rules(family, name, chain, rules):
                    raise ValueError("review existing nftables input policy")
            continue
        raise ValueError("review existing nftables policy before installing")


def apply(cfg, stage=False, targets=None):
    if OFF.exists() or FAILED.exists() or PENDING.exists():
        raise ValueError("locally disabled or pending verification")
    before = live()
    if (UNIT.exists() and UNIT.read_text() != SERVICE) or (before and not STATE.exists()):
        raise ValueError("unmanaged host firewall, review before installing")
    if not STATE.exists():
        if RULES.exists() or STATE.is_symlink() or UNIT.exists():
            raise ValueError("unmanaged host firewall files")
        guard_existing()
    text = render(cfg)
    if RULES.exists() and RULES.read_text() == text and active() == cfg["mode"]:
        # Subnet aggregation can hide a membership change in the rendered
        # rules. Keep the durable inventory even when no reload is needed.
        state = json.loads(STATE.read_text())
        if state["config"] != cfg:
            state["config"] = cfg
            write(STATE, json.dumps(state, sort_keys=True))
        return
    run(NFT, "--check", "-f", "-", data=text)
    if stage and cfg["mode"] == "enforce" and targets is not None:
        # A pre-existing outage should postpone the change without arming
        # rollback or setting a persistent failure marker on healthy hosts.
        service_health(targets, before=True)
    write(UNDO, RESET + before)
    state = {"config": cfg, "live": "", "staged": stage, "previous": {
        p.name: p.read_text() if p.exists() else None for p in (UNIT, RULES, STATE)}}
    write(PENDING, json.dumps(state))
    try:
        if cfg["mode"] == "enforce":
            run("systemd-run", "--collect", "--unit=" + TIMER, "--on-active=180s",
                "/bin/sh", "-ec", f"test ! -f {PENDING} || (touch {FAILED}; {NFT} -f {UNDO}; rm -f {PENDING})")
        run(NFT, "-f", "-", data=text)
        state["live"] = live()
        if not state["live"]:
            raise ValueError("missing firewall")
        write(PENDING, json.dumps(state))
        if cfg["mode"] == "enforce":
            if stage:
                return
            # On a fresh host RKE2 is intentionally not running yet. Do
            # not treat an active RKE2 host like an initial installation.
            if any(run("systemctl", "is-active", "--quiet", service, check=False).returncode == 0
                   for service in ("rke2-agent", "rke2-server")):
                health([("127.0.0.1", 10248)])
        confirm()
    except Exception:
        rollback()
        raise


def remove():
    if not STATE.exists() and not PENDING.exists() and not FAILED.exists():
        return
    if UNIT.exists() and UNIT.read_text() != SERVICE:
        raise ValueError("unmanaged unit")
    if PENDING.exists():
        raise ValueError("pending verification")
    if UNIT.exists():
        run("systemctl", "disable", "--now", UNIT.name)
    run(NFT, "-f", "-", data=RESET)
    for path in (UNIT, RULES, UNDO, STATE, FAILED, JOINING, ROOT/"host-firewall.nodes"):
        path.unlink(missing_ok=True)
    run("systemctl", "daemon-reload")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("render", "check", "install", "status", "remove", "confirm", "rollback", "sync", "peers"))
    parser.add_argument("--json", default="{}")
    for key in ("mode", "interfaces", "nodes", "trusted", "pods", "join", "tcp", "udp", "ssh", "api", "confirm", "local", "peers"):
        parser.add_argument("--" + key)
    args = vars(parser.parse_args())
    action = args.pop("action")
    options = json.loads(args.pop("json"))
    cfg = {k: v for k, v in args.items() if v is not None}
    cfg.update(options.get("config", {}))
    if action == "render":
        print(render(cfg), end="")
        return
    if action == "check":
        run(NFT, "--check", "-f", "-", data=render(cfg))
        return
    if action == "status":
        print(active(), "local-off" if OFF.exists() else "rollback" if FAILED.exists() else "")
        return
    with open("/run/kube-dc-host-firewall.lock", "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        if action == "remove":
            remove()
            return
        if action == "rollback":
            rollback()
            return
        if action == "confirm":
            confirm()
            return
        ROOT.mkdir(mode=0o755, exist_ok=True)
        if action == "peers":
            cfg = json.loads(STATE.read_text())["config"]
            nodes = set(split(cfg["nodes"]))
            nodes.update(address(a) for a in options.get("add", []))
            nodes.difference_update(address(a) for a in options.get("remove", []))
            # Topology can change after the CNI moves a node address to a
            # bridge. Discover the current interfaces and peers again.
            cfg.pop("interfaces", None)
            cfg.pop("peers", None)
            record = ROOT / "host-firewall.nodes"
            if options.get("removedNode") and record.exists():
                records = json.loads(record.read_text())
                records.pop(options["removedNode"], None)
                write(record, json.dumps(records))
            cfg["nodes"] = ",".join(sorted(nodes))
            # Bridge the time between pre-authorization and registration.
            # A failed join must not create permanent trust in a public IP.
            pending = json.loads(JOINING.read_text()) if JOINING.exists() else {}
            for a in options.get("add", []):
                pending[address(a)] = time.time() + 3600
            for a in options.get("remove", []):
                pending.pop(address(a), None)
            write(JOINING, json.dumps(pending))
        if action == "sync":
            # The previous reconciler can have exited after staging and
            # before confirmation. Restore the last committed policy first.
            # Do not confirm an unverified change or clear any failure latch.
            if PENDING.exists() and not OFF.exists() and not FAILED.exists():
                rollback(interrupted=True)
            path = ROOT / "host-firewall.nodes"
            records = inventory(json.loads(path.read_text()) if path.exists() else {}, options["inventory"], time.time())
            members = {a for record in records.values() for a in record["ips"]}
            if JOINING.exists():
                pending = {a: expiry for a, expiry in json.loads(JOINING.read_text()).items()
                           if expiry > time.time() and a not in members}
                write(JOINING, json.dumps(pending))
                members.update(pending)
            cfg["nodes"] = ",".join(sorted(members))
            peers = sorted({address(host) for host, port in options["targets"] if port == 10250})
            cfg["peers"] = ",".join(peers)
            write(path, json.dumps(records))
        stage = action == "sync"
        if stage and FAILED.exists() and not OFF.exists():
            # A rolled-back node can still help a healthy peer verify
            # ingress. Never change its local policy until manual recovery.
            probe_peers(peers)
        apply(local_config(cfg), stage, options.get("targets"))
        if stage:
            if PENDING.exists():
                if peers:
                    probe_peers(peers)
                service_health(options["targets"])
                if peers:
                    wait_for_peer(peers)
            else:
                probe_peers(peers)
            print(json.dumps({"pending": PENDING.exists(), "counters": counters()}))


if __name__ == "__main__":
    main()
