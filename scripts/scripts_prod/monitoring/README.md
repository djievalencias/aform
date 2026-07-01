# Monitoring — Grafana Alloy + LGTM Stack

Grafana Alloy runs on the production VM and ships three observability signals to Grafana Cloud.

## Signal Status

| Signal | Status | Notes |
|--------|--------|-------|
| Metrics | Working | App metrics on `:9091/metrics`, host metrics via node exporter |
| Logs | Working | Collected from `aform-server.service` systemd journal |
| Traces | Pending deployment | Alloy ready; app needs redeployment with OTel code |

## Architecture

```
VM (ip-172-31-165-53)
│
├── aform-server.service          (Gin web app — :8080)
│     ├── stdout/stderr ──────────────────────────────────────────────┐
│     └── OTLP traces → :4317 (after redeployment) ──────────────┐   │
│                                                                  │   │
├── Prometheus metrics server     (:9091/metrics)                 │   │
│                                                                  │   │
└── alloy.service                                                  │   │
      │                                                            │   │
      ├── prometheus.scrape.aform_app  ← pulls :9091/metrics       │   │
      ├── prometheus.exporter.unix     ← host CPU/Mem/Disk/Net     │   │
      ├── prometheus.remote_write ─────────────────► Grafana Mimir │   │
      │                                                             │   │
      ├── loki.source.journal ← aform-server.service journal ◄─────┘   │
      ├── loki.write ──────────────────────────────► Grafana Loki       │
      │                                                                  │
      ├── otelcol.receiver.otlp  (:4317 gRPC / :4318 HTTP) ◄───────────┘
      └── otelcol.exporter.otlp ──────────────────► Grafana Tempo
```

## Credentials

All credentials are stored in AWS Secrets Manager — nothing on disk.

- **Secret name:** `devopsinstitute/grafana/api_key`
- **Region:** `ap-southeast-3`

| Secret key | Purpose |
|---|---|
| `grafana_cloud_access_api_key` | API key used for all three signals |
| `metrics url` | Prometheus remote write endpoint |
| `metrics username` | Prometheus basic auth user |
| `logs url` | Loki push endpoint |
| `logs username` | Loki basic auth user |
| `traces url` | Tempo OTLP endpoint |
| `traces username` | Tempo basic auth user |

The VM's IAM role (`Group6-aform-prod-public-role`) must have `secretsmanager:GetSecretValue`
permission on `arn:aws:secretsmanager:ap-southeast-3:*:secret:devopsinstitute/grafana/api_key*`.

Credentials are fetched fresh by `alloy-start.sh` on every Alloy restart — the env file lives in
memory only (`/run`) and is never written to persistent storage.

## Metrics Covered

| Metric | Source | PromQL |
|--------|--------|--------|
| Uptime | App — `process_start_time_seconds` | `time() - process_start_time_seconds{job="aform"}` |
| CPU Utilization | Host — node exporter | `rate(node_cpu_seconds_total{mode!="idle"}[5m]) * 100` |
| Memory Utilization | Host — node exporter | `node_memory_MemTotal_bytes - node_memory_MemAvailable_bytes` |
| Disk I/O | Host — node exporter | `rate(node_disk_read_bytes_total[5m])` |
| Network I/O | Host — node exporter | `rate(node_network_receive_bytes_total[5m])` |
| Throughput (RPS) | App — `http_requests_total` | `rate(http_requests_total{job="aform"}[1m])` |
| Latency (p99) | App — `http_request_duration_seconds` | `histogram_quantile(0.99, rate(http_request_duration_seconds_bucket[5m]))` |
| Error Rate | App — `http_request_errors_total` | `rate(http_request_errors_total{job="aform"}[5m])` |

## File Structure

```
monitoring/
├── README.md
├── alloy-start.sh                    # systemd ExecStart — fetches secrets, starts Alloy
└── configs/
    ├── config.alloy                  # Alloy pipeline (metrics + logs + traces)
    └── alloy.service.d/
        └── env.conf                  # systemd drop-in overriding ExecStart
```

## Known Issues & Fixes Applied

| Issue | Root Cause | Fix |
|-------|-----------|-----|
| Metrics 404 on `:8080` | Assumed Gin exposes `/metrics`; actually a separate server on `:9091` | Updated scrape target to `127.0.0.1:9091` |
| Logs not collected | Config matched `aform.service`; app runs as `aform-server.service` | Updated `matches` in `loki.source.journal` |
| Secret fetch silent failure | `set -e` does not catch failed command substitutions in bash | Added explicit empty-string check after AWS CLI call |
| Wrong AWS region | Used `ap-southeast-1`; instance is in `ap-southeast-3` | Updated region in `alloy-start.sh` |
| Secret value is JSON | Expected plain string; secret stores all credentials as JSON object | Updated script to parse with `jq` |

## Fresh VM Installation

### 1. Install Alloy

```bash
sudo mkdir -p /etc/apt/keyrings

curl -fsSL https://apt.grafana.com/gpg.key \
  | sudo gpg --dearmor -o /etc/apt/keyrings/grafana.gpg

echo "deb [signed-by=/etc/apt/keyrings/grafana.gpg] https://apt.grafana.com stable main" \
  | sudo tee /etc/apt/sources.list.d/grafana.list

sudo apt update && sudo apt install -y alloy jq awscli
```

### 2. Deploy config files

```bash
sudo cp configs/config.alloy /etc/alloy/config.alloy
sudo cp alloy-start.sh /usr/local/bin/alloy-start.sh
sudo chmod +x /usr/local/bin/alloy-start.sh

sudo mkdir -p /etc/systemd/system/alloy.service.d
sudo cp configs/alloy.service.d/env.conf /etc/systemd/system/alloy.service.d/env.conf

sudo systemctl daemon-reload
```

### 3. Start Alloy

```bash
sudo systemctl enable alloy
sudo systemctl start alloy
sudo systemctl status alloy
```

### 4. Verify

```bash
# Confirm metrics endpoint is up
curl -s http://127.0.0.1:9091/metrics | head -5

# Live Alloy logs
sudo journalctl -u alloy -f

# Alloy UI via SSH tunnel (from local machine)
# ssh -i ~/.ssh/Group6-aform-prod.pem -L 12345:localhost:12345 ubuntu@group6-aform-prod.devopsinstitute.id
# Then open http://localhost:12345
```

In Grafana Cloud → Explore:
- **Mimir:** `up{job="aform"}` → should return `1`
- **Loki:** `{job="aform"}` → should show app logs
- **Tempo:** search by service `aform` (active after app redeployment)

## Deploying a Config Change

```bash
scp -i ~/.ssh/Group6-aform-prod.pem \
  scripts/scripts_prod/monitoring/configs/config.alloy \
  ubuntu@group6-aform-prod.devopsinstitute.id:/tmp/config.alloy

ssh -i ~/.ssh/Group6-aform-prod.pem ubuntu@group6-aform-prod.devopsinstitute.id \
  "sudo cp /tmp/config.alloy /etc/alloy/config.alloy && sudo systemctl restart alloy"
```
