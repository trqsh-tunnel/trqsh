#!/usr/bin/env bash
# Bootstrap script for Ubuntu 24.04 regional trqsh edge servers (AWS Lightsail / EC2).
# Installs Docker, tunes kernel networking for high-throughput QUIC/HTTP3/TCP/UDP
# tunneling, and prepares /opt/trqsh for docker-compose.edge.yml.
set -euo pipefail

export DEBIAN_FRONTEND=noninteractive

echo "[trqsh] Applying high-throughput kernel network sysctls..."
cat <<'EOF' >/etc/sysctl.d/99-trqsh-edge.conf
# QUIC / HTTP/3 / UDP tunnel socket buffers (7.5 MiB+)
net.core.rmem_max = 16777216
net.core.wmem_max = 16777216
net.core.rmem_default = 262144
net.core.wmem_default = 262144

# TCP BBR + Fair Queueing for low-latency WAN links
net.core.default_qdisc = fq
net.ipv4.tcp_congestion_control = bbr

# High connection concurrency & fast backlog draining
net.core.somaxconn = 65535
net.core.netdev_max_backlog = 32768
net.ipv4.tcp_max_syn_backlog = 16384
net.ipv4.tcp_tw_reuse = 1
net.ipv4.tcp_fastopen = 3

# Keep OS outbound ephemeral ports cleanly above trqsh's 10000-49999 tunnel pool
net.ipv4.ip_local_port_range = 50000 65535

# Allow distroless nonroot container (uid 65532) to bind :80/:443 in hostNetwork mode
net.ipv4.ip_unprivileged_port_start = 80

# Conntrack headroom for high-PPS UDP & TCP tunnels
net.netfilter.nf_conntrack_max = 524288
EOF
modprobe tcp_bbr || true
modprobe nf_conntrack || true
sysctl --system >/dev/null

echo "[trqsh] Raising open-file limits..."
cat <<'EOF' >/etc/security/limits.d/99-trqsh.conf
* soft nofile 1048576
* hard nofile 1048576
root soft nofile 1048576
root hard nofile 1048576
EOF

if ! command -v docker >/dev/null 2>&1; then
  echo "[trqsh] Installing Docker Engine + Compose plugin..."
  apt-get update -qq
  apt-get install -y -qq ca-certificates curl gnupg
  install -m 0755 -d /etc/apt/keyrings
  curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
  chmod a+r /etc/apt/keyrings/docker.asc
  echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu $(. /etc/os-release && echo "$VERSION_CODENAME") stable" \
    >/etc/apt/sources.list.d/docker.list
  apt-get update -qq
  apt-get install -y -qq docker-ce docker-ce-cli containerd.io docker-compose-plugin
  systemctl enable --now docker
fi

mkdir -p /opt/trqsh/tls
chown -R 65532:65532 /opt/trqsh/tls
chmod 700 /opt/trqsh/tls

echo "[trqsh] Edge host bootstrap complete."
