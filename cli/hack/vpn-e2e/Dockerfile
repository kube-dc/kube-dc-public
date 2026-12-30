# Both sides of cli/hack/vpn-e2e/run.sh: the person's computer (systemd,
# logind, systemd-resolved) and the cloud (peer.py).
ARG BASE=ubuntu:24.04
FROM ${BASE}
RUN if command -v apt-get >/dev/null; then \
      apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        systemd systemd-resolved dbus libpam-systemd ca-certificates curl iproute2 iputils-ping python3 wireguard-tools openssl procps; \
    else \
      dnf install -y --setopt=install_weak_deps=False \
        systemd systemd-resolved dbus-broker systemd-pam ca-certificates curl iproute iputils python3 wireguard-tools openssl util-linux procps-ng; \
    fi
RUN useradd -m dev && useradd -m other
RUN systemctl enable systemd-resolved.service; systemctl mask systemd-udevd.service systemd-udev-trigger.service console-getty.service getty@.service systemd-logind-varlink.socket || true
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
