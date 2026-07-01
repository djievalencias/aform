#!/bin/bash
set -euo pipefail

PUBLIC_EC2_SUBNET="172.31.160.0/25"
SONARQUBE_VERSION="10.4.1.88267"
ZIP_URL="https://binaries.sonarsource.com/Distribution/sonarqube/sonarqube-${SONARQUBE_VERSION}.zip"

echo iptables-persistent iptables-persistent/autosave_v4 boolean true | sudo debconf-set-selections
echo iptables-persistent iptables-persistent/autosave_v6 boolean true | sudo debconf-set-selections

sudo apt-get update
sudo DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
  openjdk-17-jdk unzip curl iptables-persistent

# Kernel limits required by Elasticsearch (embedded in SonarQube)
sudo tee /etc/sysctl.d/99-sonarqube.conf > /dev/null <<EOF
vm.max_map_count=524288
fs.file-max=131072
EOF
sudo sysctl --system

sudo tee /etc/security/limits.d/99-sonarqube.conf > /dev/null <<EOF
sonarqube   -   nofile   131072
sonarqube   -   nproc    8192
EOF

id sonarqube >/dev/null 2>&1 || \
  sudo useradd --system --home /opt/sonarqube --shell /bin/bash sonarqube

# Download + extract
cd /tmp
curl -fSL -o "sonarqube-${SONARQUBE_VERSION}.zip" "$ZIP_URL"
sudo rm -rf /opt/sonarqube
sudo unzip -q "sonarqube-${SONARQUBE_VERSION}.zip" -d /opt/
sudo mv "/opt/sonarqube-${SONARQUBE_VERSION}" /opt/sonarqube
sudo chown -R sonarqube:sonarqube /opt/sonarqube

# Configuration
sudo -u sonarqube tee /opt/sonarqube/conf/sonar.properties > /dev/null <<EOF
sonar.web.host=0.0.0.0
sonar.web.port=9000
sonar.web.context=/
sonar.core.serverBaseURL=https://group6-aform-sonarqube.devopsinstitute.id

sonar.web.javaOpts=-Xmx512m -Xms256m -XX:+HeapDumpOnOutOfMemoryError
sonar.ce.javaOpts=-Xmx512m -Xms256m -XX:+HeapDumpOnOutOfMemoryError
sonar.search.javaOpts=-Xmx1g -Xms1g -XX:+HeapDumpOnOutOfMemoryError

sonar.path.data=/opt/sonarqube/data
sonar.path.temp=/opt/sonarqube/temp
sonar.log.level=INFO
EOF

# systemd unit
sudo tee /etc/systemd/system/sonarqube.service > /dev/null <<'EOF'
[Unit]
Description=SonarQube service
After=network.target

[Service]
Type=forking
User=sonarqube
Group=sonarqube
ExecStart=/opt/sonarqube/bin/linux-x86-64/sonar.sh start
ExecStop=/opt/sonarqube/bin/linux-x86-64/sonar.sh stop
LimitNOFILE=131072
LimitNPROC=8192
TimeoutStartSec=5min
Restart=on-failure
RestartSec=15

[Install]
WantedBy=multi-user.target
EOF

sudo systemctl daemon-reload
sudo systemctl enable --now sonarqube

# Firewall: only the public EC2 subnet may reach :9000 and :22
sudo iptables -F
sudo iptables -P INPUT ACCEPT
sudo iptables -P FORWARD ACCEPT
sudo iptables -P OUTPUT ACCEPT

sudo iptables -A INPUT -i lo -j ACCEPT
sudo iptables -A INPUT -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT
sudo iptables -A INPUT -s "$PUBLIC_EC2_SUBNET" -p tcp --dport 9000 -j ACCEPT
sudo iptables -A INPUT -s "$PUBLIC_EC2_SUBNET" -p tcp --dport 22   -j ACCEPT

sudo iptables -P INPUT DROP
sudo iptables -P FORWARD DROP
sudo netfilter-persistent save

echo "Waiting for SonarQube to reach status=UP (1–3 minutes on first run)..."
for i in $(seq 1 60); do
  RESP=$(curl -s --max-time 3 http://127.0.0.1:9000/api/system/status || true)
  echo "  [$i] $RESP"
  if echo "$RESP" | grep -q '"status":"UP"'; then
    echo "SonarQube is up on :9000"
    exit 0
  fi
  sleep 5
done
echo "SonarQube did not reach UP in time."
echo "Check: sudo journalctl -u sonarqube -n 200 --no-pager"
echo "Check: sudo tail -n 100 /opt/sonarqube/logs/sonar.log /opt/sonarqube/logs/es.log"
exit 1
