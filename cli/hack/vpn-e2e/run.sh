#!/usr/bin/env bash
# kube-dc vpn connect and its service on a Linux with systemd, logind and
# systemd-resolved, against a real WireGuard peer (peer.py). Containers only:
# this computer's networks are not touched. Needs Docker 28 or later and the
# kernel's wireguard module.
#
#   cli/hack/vpn-e2e/run.sh <kube-dc binary> [base image]
#   cli/hack/vpn-e2e/run.sh <file.deb|file.rpm> [base image] <newer file>
#
# The second form is for the packages of Kube-DC Desktop, which bundle kube-dc:
# installed, used by an ordinary user, upgraded while connected, removed.
set -euo pipefail
binary=$(realpath "$1") base=${2:-ubuntu:24.04} newer=${3:+$(realpath "$3")}
case "$binary" in
  *.deb | *.rpm)
    [ -n "$newer" ] || { echo "usage: run.sh <package> <base image> <newer package>" >&2; exit 2; }
    mount=(-v "$binary:/package/old.${binary##*.}:ro" -v "$newer:/package/new.${newer##*.}:ro") ;;
  *) mount=(-v "$binary:/usr/bin/kube-dc:ro") newer= ;;
esac
dir=$(cd "$(dirname "$0")" && pwd)
id=vpn-e2e-$$ image=kube-dc-vpn-e2e:$(echo "$base" | tr -c 'a-z0-9\n' '-')
subnet=172.31.$((RANDOM % 250)).0/24 failed=0

cleanup() {
  [ "$failed" = 0 ] || { echo "--- service log"; docker exec "$id-pc" journalctl -u kube-dc-vpn --no-pager -n 40 || true; echo "--- connect"; docker exec "$id-pc" sh -c 'tail -n 5 /home/dev/out /home/dev/err; loginctl list-sessions' || true; }
  docker rm -f "$id-pc" "$id-cloud" >/dev/null 2>&1 || true
  docker network rm "$id" >/dev/null 2>&1 || true
}
trap cleanup EXIT

docker build -q -t "$image" --build-arg BASE="$base" "$dir" >/dev/null
docker network create --subnet "$subnet" "$id" >/dev/null
docker run -d --name "$id-cloud" --network "$id" --cap-add NET_ADMIN "$image" sleep infinity >/dev/null
docker run -d --name "$id-pc" --network "$id" --cap-add NET_ADMIN --cap-add SYS_ADMIN --device /dev/net/tun \
  --tmpfs /run --tmpfs /tmp --cgroupns private --security-opt writable-cgroups=true \
  --security-opt seccomp=unconfined --security-opt apparmor=unconfined \
  "${mount[@]}" "$image" >/dev/null

pc() { docker exec "$id-pc" "$@"; }
person() { docker exec -u dev -e HOME=/home/dev -w /home/dev "$id-pc" "$@"; }
cloud() { docker exec "$id-cloud" "$@"; }
ok() { echo "ok    $*"; }
bad() { echo "FAIL  $*"; failed=1; }
check() { local what=$1; shift; if "$@" >/dev/null 2>&1; then ok "$what"; else bad "$what"; fi; }
refused() { local what=$1; shift; if "$@" >/dev/null 2>&1; then bad "$what"; else ok "$what"; fi; }
must() { [ "$failed" = 0 ] || { echo "FAILED on $base: the rest needs this"; exit 1; }; }
within() { local n=$1 what=$2 i; shift 2; for ((i = 0; i < n * 5; i++)); do if "$@" >/dev/null 2>&1; then ok "$what"; return; fi; sleep 0.2; done; bad "$what"; }

ip=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$id\").IPAddress}}" "$id-cloud")
cloud openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 -subj /CN=test \
  -addext subjectAltName=DNS:backend.test.example -keyout /tmp/tls.key -out /tmp/tls.crt 2>/dev/null
docker cp -q "$dir/peer.py" "$id-cloud:/peer.py"
docker exec -d "$id-cloud" python3 /peer.py "$ip"
within 10 "the cloud is up" cloud grep -q ready /tmp/peer.log

within 30 "systemd is up" pc sh -c 'systemctl is-system-running | grep -Eq "running|degraded"'
# With the network as it is: the names below are of the test only.
package() {
  if [ "${binary##*.}" = deb ]; then
    pc sh -c "export DEBIAN_FRONTEND=noninteractive; { [ -d /var/lib/apt/lists/partial ] && ls /var/lib/apt/lists/*_Packages* >/dev/null 2>&1 || apt-get update -qq; } && $1" >/tmp/$id.log 2>&1
  else
    pc sh -c "$1" >/tmp/$id.log 2>&1
  fi || { tail -n 20 /tmp/$id.log; return 1; }
}
bundled="/opt/Kube-DC Desktop/resources/bin/kube-dc"
if [ -n "$newer" ]; then
  if package "$([ "${binary##*.}" = deb ] && echo apt-get install -y -qq || echo dnf install -y -q) /package/old.${binary##*.}"; then ok "the package installs"; else bad "the package installs"; fi; must
  # What the app starts.
  pc ln -s "$bundled" /usr/local/bin/kube-dc
fi
cloud cat /tmp/tls.crt | docker exec -i "$id-pc" sh -c 'cat > /tmp/ca.crt; if [ -d /etc/pki/ca-trust/source/anchors ]; then cp /tmp/ca.crt /etc/pki/ca-trust/source/anchors/; update-ca-trust; else cp /tmp/ca.crt /usr/local/share/ca-certificates/test.crt; update-ca-certificates; fi' >/dev/null 2>&1
pc sh -c "mkdir -p /etc/systemd/resolved.conf.d; printf '[Resolve]\nDNS=$ip\nDNSSEC=no\n' > /etc/systemd/resolved.conf.d/t.conf; systemctl restart systemd-resolved; echo nameserver 127.0.0.53 > /etc/resolv.conf"
# The stored sign-in and context of `kube-dc login`.
docker exec -i -u dev -e HOME=/home/dev -w /home/dev "$id-pc" python3 - <<'PY'
import base64, datetime, hashlib, json, os
server = "https://kube-api.test.example:6443"
later = datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(hours=5)
end = later.strftime("%Y-%m-%dT%H:%M:%SZ")
part = lambda v: base64.urlsafe_b64encode(json.dumps(v).encode()).decode().rstrip("=")
token = part({"alg": "RS256", "typ": "JWT"}) + "." + part({"iss": "https://login.test.example/realms/acme", "azp": "kube-dc", "typ": "Bearer",
  "aud": ["kube-dc"], "org": "acme", "sub": "dev", "exp": int(later.timestamp())}) + ".test-token"
os.makedirs(".kube-dc/credentials", 0o700, exist_ok=True); os.makedirs(".kube", 0o700, exist_ok=True)
os.chmod(".kube-dc", 0o700)
rec = {"server": server, "keycloak_url": "https://login.test.example", "realm": "acme", "client_id": "kube-dc", "access_token": token,
       "refresh_token": "r", "access_token_expiry": end, "refresh_token_expiry": end, "user": {"email": "", "org": "acme", "groups": [], "namespaces": []},
       "generation": "g1", "created_at": end, "updated_at": end}
record = ".kube-dc/credentials/" + hashlib.sha256(server.encode()).hexdigest()[:16] + "-acme.json"
json.dump(rec, open(record, "w")); os.chmod(record, 0o600)
json.dump({"apiVersion": "v1", "kind": "Config", "current-context": "kube-dc/test.example/acme/dev",
  "clusters": [{"name": "c", "cluster": {"server": server}}], "users": [{"name": "u", "user": {}}],
  "contexts": [{"name": "kube-dc/test.example/acme/dev", "context": {"cluster": "c", "user": "u", "namespace": "acme-dev"}}]}, open(".kube/config", "w"))
PY

# connect runs until its standard input is closed; its lines go to ~/out.
connect() {
  person rm -f out err
  docker exec -d -u dev -e HOME=/home/dev -w /home/dev "$id-pc" sh -c 'sleep 1000 | kube-dc vpn connect -o json >out 2>err'
}
hang_up() { pc pkill -x sleep; }
state() { person tail -n 1 out | grep -q "\"state\":\"$1\""; }
code() { person tail -n 1 out | grep -q "\"code\":\"$1\""; }
no_tunnel() { ! pc ip link show kube-dc-vpn && ! pc ip route | grep -q "10.0.10.0/24 dev kube-dc-vpn" && ! pc resolvectl domain | grep -q acme-dev; }
gone() { ! pc pgrep -f "vpn connect" ; }
web() { pc curl -fsS -m 3 "http://$1/"; }

# finds <line> <code>: kube-dc vpn check has exactly this problem.
finds() {
  local got; got=$(person kube-dc vpn check -o json | grep -o '"id":"[a-zA-Z]*","result":"problem","code":"[a-zA-Z]*"' | cut -d'"' -f4,12 | tr '\n' ' ')
  [ "$got" = "$1\"$2 " ] || { echo "      vpn check finds: $got"; return 1; }
}
report() { local what="vpn check: $1"; shift; if finds "$@"; then ok "$what"; else bad "$what"; fi; }

# What a display manager does, without a screen.
sit_down() {
  pc sh -c 'printf "account required pam_permit.so\nsession required pam_systemd.so\n" >/etc/pam.d/seat'
  pc systemd-run -q --unit=seat --uid=dev -p PAMName=seat -E XDG_SESSION_CLASS=user -E XDG_SESSION_TYPE=wayland tail -f /dev/null
  within 5 "the person has a session" sh -c "docker exec $id-pc loginctl list-sessions --no-legend | grep -q dev"; must
}
installed() { pc sh -c "/usr/local/bin/kube-dc version -o json | grep -q '\"$1\"' && [ \"\$(sha256sum < /opt/kube-dc-vpn/kube-dc)\" = \"\$(sha256sum < '$bundled')\" ] && systemctl is-active kube-dc-vpn.socket"; }
nothing_left() { pc sh -c '! ls -d /opt/kube-dc-vpn "/opt/Kube-DC Desktop" /usr/bin/kube-dc-desktop /etc/systemd/system/kube-dc-vpn.* /etc/systemd/system/sockets.target.wants/kube-dc-vpn.socket /run/kube-dc-vpn.sock 2>/dev/null | grep .'; }

if [ -n "$newer" ]; then
  # From the file names, which the packages' versions are compared with below.
  version() { sed -n 's/.*kube-dc-desktop[-_]\([0-9.]*[0-9]\)[._].*/\1/p' <<<"$(basename "$1")"; }
  [ "$(printf '%s\n' "$(version "$binary")" "$(version "$newer")" | sort -V | tail -n 1)" != "$(version "$binary")" ] || { echo "the second package is not newer" >&2; exit 2; }
  check "its VPN service is set up" installed "$(pc /usr/local/bin/kube-dc version -o json | sed -n 's/.*"version": *"\([^"]*\)".*/\1/p')"
  refused "and does not run yet" pc pgrep -f "vpn service run"
  sit_down
  connect; within 20 "an ordinary user connects without a question" state connected; must
  check "a Project address answers" web 10.0.10.9
  before=$(pc sha256sum /opt/kube-dc-vpn/kube-dc)
  if package "$([ "${newer##*.}" = deb ] && echo dpkg -i || echo "dnf install -y -q --disablerepo='*'") /package/new.${newer##*.}"; then ok "a newer package installs meanwhile"; else bad "a newer package installs meanwhile"; fi
  check "it is the newer one" pc sh -c "dpkg-query -W -f '\${Version}' kube-dc-desktop 2>/dev/null | grep -qx '$(version "$newer")' || rpm -q --qf '%{VERSION}' kube-dc-desktop 2>/dev/null | grep -qx '$(version "$newer")'"
  check "with its own VPN service" pc sh -c "[ \"\$(sha256sum < /opt/kube-dc-vpn/kube-dc)\" = \"\$(sha256sum < '$bundled')\" ] && systemctl is-active kube-dc-vpn.socket"
  refused "not the one before" [ "$(pc sha256sum /opt/kube-dc-vpn/kube-dc)" = "$before" ]
  within 30 "the connection is there again" web 10.0.10.9
  within 5 "and says so" state connected
  hang_up; within 15 "it ends" gone; check "nothing of it is left" no_tunnel
  connect; within 20 "the newer kube-dc connects" state connected
  if package "$([ "${newer##*.}" = deb ] && echo dpkg -r || echo rpm -e) kube-dc-desktop"; then ok "the package is removed while connected"; else bad "the package is removed while connected"; fi
  within 10 "the VPN ends" no_tunnel
  check "nothing is left" nothing_left
  refused "also no service" pc pgrep -f "vpn service run"
  rm -f "/tmp/$id.log"
  [ "$failed" = 0 ] && echo "PASS on $base" || { echo "FAILED on $base"; exit 1; }
  exit 0
fi

report "no service" service ServiceMissing
connect; within 10 "without the service: ServiceMissing" code ServiceMissing; must
refused "an ordinary user cannot install the service" person kube-dc vpn service install
check "the service installs" pc kube-dc vpn service install
check "and says so" sh -c "docker exec -u dev -e HOME=/home/dev $id-pc kube-dc vpn service status -o json | grep -q '\"current\": true'"

connect; within 10 "nobody at this computer: Forbidden" code Forbidden
report "nobody at this computer" service Forbidden
refused "and no device was made" cloud grep -q "api POST" /tmp/peer.log
sit_down

check "the gateways of a named sign-in" sh -c "docker exec -u dev -e HOME=/home/dev $id-pc kube-dc vpn gateways -o json --server https://kube-api.test.example:6443 --realm acme --expect-generation g1 | grep -q '\"reachKnown\": true'"
refused "the gateways of another login" person kube-dc vpn gateways -o json --server https://kube-api.test.example:6443 --realm acme --expect-generation g2
check "vpn check: no problem with the VPN off" sh -c "docker exec -u dev -e HOME=/home/dev $id-pc kube-dc vpn check -o json | grep -q '\"connected\":false,\"ok\":true'"
cloud touch /tmp/no-project; report "no Project" gateway NoGateway; cloud rm /tmp/no-project
before=$(pc ip route show default)
connect; within 20 "connected" state connected; must
check "a Project address answers" web 10.0.10.9
check "a Project name answers" web web.acme-dev.svc.cluster.local
check "its short form answers" web web.acme-dev.svc
check "a public name still resolves" pc getent hosts www.test.example
refused "Project names are not asked elsewhere" cloud grep -q "dns public .*svc" /tmp/peer.log
refused "public names are not asked in the VPN" cloud grep -q "dns vpn .*example" /tmp/peer.log
check "the default route is the same" [ "$(pc ip route show default)" = "$before" ]
check "only the gateway's routes" [ "$(pc ip route show dev kube-dc-vpn | awk '{print $1}' | sort | tr '\n' ' ')" = "10.0.10.0/24 10.96.0.0/12 172.29.0.1 " ]
docker exec -d "$id-pc" python3 -m http.server 8080 --bind 0.0.0.0
here=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$id\").IPAddress}}" "$id-pc")
within 5 "a program here listens" cloud curl -fsS -m 2 "http://$here:8080/"
refused "the gateway cannot connect to it" cloud curl -fsS -m 2 http://172.29.0.2:8080/
refused "nor ping this computer" cloud ping -c 1 -W 2 172.29.0.2
check "one connection per person" sh -c "docker exec -u dev -e HOME=/home/dev $id-pc sh -c 'kube-dc vpn connect -o json </dev/null' | grep -q AlreadyConnected"
check "another person is refused" sh -c "docker exec -u other $id-pc python3 -c 'import socket; s=socket.socket(socket.AF_UNIX); s.connect(\"/run/kube-dc-vpn.sock\"); s.sendall(b\"{\\\"version\\\":1}\\n\"); print(s.recv(4096))' | grep -q Forbidden"
refused "no key in the output or the log" sh -c "docker exec $id-pc sh -c 'cat /home/dev/out /home/dev/err; journalctl -u kube-dc-vpn' | grep -Eq '[A-Za-z0-9+/]{43}='"

check "vpn check: all is well" sh -c "docker exec -u dev -e HOME=/home/dev $id-pc kube-dc vpn check -o json > /tmp/$id.json && ! grep -Eq '\"(problem|skipped)\"' /tmp/$id.json"
refused "and no key or token in it" grep -Eq "[A-Za-z0-9+/]{43}=|test-token" "/tmp/$id.json"
rm -f "/tmp/$id.json"
pc ip link add corp type dummy; pc ip link set corp up; pc ip route add 10.0.10.128/25 dev corp
report "another VPN" otherConnections OtherConnection
pc ip route del 10.0.10.128/25 dev corp; pc ip route add 10.0.10.0/24 dev corp table 99; pc ip rule add to 10.0.10.0/24 lookup 99
report "another VPN with a routing table of its own" otherConnections OtherConnection
pc ip rule del to 10.0.10.0/24 lookup 99; pc ip link del corp

pc ip link add lan0 type veth peer name lan1; pc ip link set lan1 up; pc ip link set lan0 up; pc ip address add 10.0.10.77/24 dev lan0
within 15 "a local network with a Project's addresses is reported" sh -c "docker exec $id-pc tail -n 1 /home/dev/out | grep -q '\"project\":\"dev\",\"reason\":\"LocalNetwork\"'"
check "and keeps them" sh -c "docker exec $id-pc ip route get 10.0.10.5 | grep -q lan0"
report "a local network" addresses AddressClash
check "the other addresses stay" pc sh -c 'ip route get 10.96.0.10 | grep -q kube-dc-vpn'
pc ip link del lan0
within 15 "without it the Project is back" web 10.0.10.9

pc resolvectl revert kube-dc-vpn
report "names taken away" names NamesLost
pc sh -c "cp /etc/nsswitch.conf /tmp/nss; sed 's/ resolve / /' /tmp/nss > /etc/nsswitch.conf; echo nameserver $ip > /etc/resolv.conf"
report "a resolver without names per interface" names NamesNotSupported
pc sh -c 'cat /tmp/nss > /etc/nsswitch.conf; echo nameserver 127.0.0.53 > /etc/resolv.conf'

pc pkill -KILL -f "vpn service run"
within 2 "a killed service leaves nothing" no_tunnel
within 20 "and connect connects again" web web.acme-dev.svc.cluster.local
pc pkill -KILL -f "vpn connect"
within 5 "a killed connect leaves nothing" no_tunnel
hang_up || true
connect; within 20 "the next one frees the device and connects" state connected

cloud ip link set wg0 down
check "a silent gateway leaves public names alone" pc getent hosts www.test.example
report "a silent gateway" gatewayAnswers NoAnswer
hang_up
within 15 "closing its input ends connect" gone
check "it says so" state disconnected
check "nothing is left" no_tunnel
check "every device made so far is revoked" [ "$(cloud grep -c 'api POST /devices$' /tmp/peer.log)" = "$(cloud grep -c 'api DELETE' /tmp/peer.log)" ]
connect; within 45 "a gateway that does not answer: NoAnswer" code NoAnswer
cloud ip link set wg0 up

connect; within 20 "connected again" state connected
pc systemctl stop seat.service
within 20 "the person leaves the computer: the VPN ends" code Forbidden
check "nothing is left then" no_tunnel
within 45 "the idle service ends" sh -c "! docker exec $id-pc pgrep -f 'vpn service run'"
check "the service uninstalls" pc kube-dc vpn service uninstall
check "without a trace" pc sh -c '! ls /opt/kube-dc-vpn /etc/systemd/system/kube-dc-vpn.* /etc/systemd/system/sockets.target.wants/kube-dc-vpn.socket /run/kube-dc-vpn.sock 2>/dev/null | grep .'
docker exec -d "$id-pc" python3 -c '
import os, socket
s = socket.socket(socket.AF_UNIX); s.bind("/run/kube-dc-vpn.sock"); os.chmod("/run/kube-dc-vpn.sock", 0o666); s.listen()
while True:
    c, _ = s.accept(); c.recv(100); c.sendall(b"{\"version\":2}\n"); c.close()'
within 5 "a service of another version" pc test -S /run/kube-dc-vpn.sock
report "another version" service VersionMismatch

[ "$failed" = 0 ] && echo "PASS on $base" || { echo "FAILED on $base"; exit 1; }
