#!/usr/bin/env python3
"""The cloud of run.sh: a WireGuard gateway, its names, a Service and the VPN API.

It answers as the backend does (ui/backend/openapi/paths/vpn.yaml) for one
Organization, one gateway and a limit of one device. Test material only.
"""
import datetime, http.server, json, os, socket, ssl, struct, subprocess, sys, threading

HERE = sys.argv[1]
LIFE = int(os.environ.get("LIFE", "3600"))
PROJECT = {"name": "dev", "cidr": "10.0.10.0/24", "dnsZone": "acme-dev.svc.cluster.local"}
NAMES = {"web.acme-dev.svc.cluster.local": "10.0.10.9", "web.acme-dev.svc": "10.0.10.9"}
PUBLIC = {"www.test.example": "192.0.2.80", "backend.test.example": HERE}
devices, made, log = {}, 0, open("/tmp/peer.log", "a", buffering=1)


def sh(*a, **k):
    return subprocess.run(a, check=True, capture_output=True, text=True, **k).stdout.strip()


def network():
    key = sh("wg", "genkey")
    open("/tmp/key", "w").write(key)
    sh("ip", "link", "add", "wg0", "type", "wireguard")
    sh("wg", "set", "wg0", "listen-port", "51820", "private-key", "/tmp/key")
    sh("ip", "address", "add", "172.29.0.1/16", "dev", "wg0")
    sh("ip", "link", "set", "wg0", "mtu", "1240", "up")
    sh("ip", "address", "add", "10.0.10.9/32", "dev", "lo")
    return sh("wg", "pubkey", input=key)


def dns(address, names, tag):
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.bind((address, 53))
    while True:
        q, who = s.recvfrom(1500)
        labels, i = [], 12
        while q[i]:
            labels.append(q[i + 1:i + 1 + q[i]].decode())
            i += 1 + q[i]
        name, kind = ".".join(labels).lower(), struct.unpack("!H", q[i + 1:i + 3])[0]
        log.write(f"dns {tag} {name}\n")
        ip = names.get(name)
        head = q[:2] + struct.pack("!HHHHH", 0x8580 if ip else 0x8583, 1, 1 if ip and kind == 1 else 0, 0, 0)
        body = q[12:i + 5]
        if ip and kind == 1:
            body += b"\xc0\x0c" + struct.pack("!HHIH", 1, 1, 5, 4) + socket.inet_aton(ip)
        s.sendto(head + body, who)


class Web(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def answer(self, code, body):
        b = json.dumps(body).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)


class Service(Web):
    def do_GET(self):
        self.answer(200, {"from": self.client_address[0]})


class API(Web):
    def route(self, method):
        global made
        n = int(self.headers.get("Content-Length") or 0)
        body = json.loads(self.rfile.read(n)) if n else {}
        p = self.path.removeprefix("/api/vpn/orgs/acme")
        log.write(f"api {method} {p}\n")
        if p == self.path:
            return self.answer(404, {"code": "NotFound", "message": "not here"})
        if not self.headers.get("Authorization", "").endswith(".test-token"):
            return self.answer(401, {"code": "Unauthorized", "message": "sign in"})
        end = (datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(seconds=LIFE)).strftime("%Y-%m-%dT%H:%M:%SZ")
        if (method, p) == ("GET", "/gateways"):
            return self.answer(200, {"gateways": [{"name": "main", "engines": ["wireguard"], "phase": "Ready", "reachKnown": True,
                                                    "projects": [] if os.path.exists("/tmp/no-project") else [PROJECT]}]})
        if (method, p) == ("POST", "/devices"):
            if devices:
                return self.answer(409, {"code": "DeviceLimit", "message": "one device only"})
            made += 1
            dev, key = f"main-{made}", body["wireguardPublicKey"]
            devices[dev] = key
            sh("wg", "set", "wg0", "peer", key, "allowed-ips", "172.29.0.2/32")
            return self.answer(201, {
                "device": {"id": dev, "gateway": "main", "kind": "app", "engine": "wireguard", "expiresAt": end},
                "connection": {"engine": "wireguard", "host": "gw.test.example", "port": 51820, "transport": "udp",
                               "tunnelAddress": "172.29.0.2", "gatewayAddress": "172.29.0.1", "serverPublicKey": PUBLIC_KEY, "mtu": 1240,
                               "routes": ["172.29.0.1/32", PROJECT["cidr"], "10.96.0.0/12"], "dnsZones": [PROJECT["dnsZone"]],
                               "projects": [PROJECT], "expiresAt": end}})
        dev = p.split("/")[2] if p.startswith("/devices/") else ""
        if dev not in devices:
            return self.answer(404, {"code": "NotFound", "message": "no such device"})
        if method == "DELETE":
            sh("wg", "set", "wg0", "peer", devices.pop(dev), "remove")
            self.send_response(204)
            return self.end_headers()
        return self.answer(200, {"id": dev, "expiresAt": end})

    def do_GET(self):
        self.route("GET")

    def do_POST(self):
        self.route("POST")

    def do_DELETE(self):
        self.route("DELETE")


PUBLIC["gw.test.example"] = HERE
PUBLIC_KEY = network()
threading.Thread(target=dns, args=("172.29.0.1", NAMES, "vpn"), daemon=True).start()
threading.Thread(target=dns, args=(HERE, PUBLIC, "public"), daemon=True).start()
threading.Thread(target=http.server.ThreadingHTTPServer(("10.0.10.9", 80), Service).serve_forever, daemon=True).start()
api = http.server.ThreadingHTTPServer((HERE, 443), API)
tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
tls.load_cert_chain("/tmp/tls.crt", "/tmp/tls.key")
api.socket = tls.wrap_socket(api.socket, server_side=True)
log.write("ready\n")
api.serve_forever()
