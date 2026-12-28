# Deployment

This guide puts FireWebhook on the internet: one Linux server, HTTPS with a real certificate,
and automatic deploys from GitHub. Plan for about 45 minutes the first time.

```mermaid
flowchart LR
    gh["GitHub Actions<br/>CI, then Deploy"] -- "push images" --> ghcr[("GitHub Container<br/>Registry")]
    gh -- "SSH: bash deploy.sh &lt;sha&gt;" --> vm
    subgraph vm["Your server (Docker Compose)"]
        caddy["Caddy :80/:443<br/>Let's Encrypt"] --> api["api"]
        caddy --> web["web (dashboard)"]
        caddy --> rcv["receiver (demo)"]
        web --> api
        api --> db[("PostgreSQL")]
        worker["worker"] --> db
        backup["backup<br/>daily pg_dump"] --> db
    end
    ghcr -- "docker pull" --> vm
    users["Browsers and<br/>your applications"] -- HTTPS --> caddy
```

- **Caddy** is the only thing reachable from outside. It gets and renews the HTTPS certificate
  and routes `/v1/*` to the API, `/receiver/*` to the demo receiver, and everything else to the
  dashboard.
- **Images are built by GitHub Actions**, not on the server, so a small server is enough.
- **Every push to `main` that passes CI** is built and deployed. Each build is tagged with its
  commit SHA, so any earlier build can be redeployed (a rollback).

Why one server and not Kubernetes or ECS: see ADR-0010.

## 1. Create a server

Any provider works as long as it gives you **Ubuntu 22.04 or 24.04, at least 1 GB of RAM, and a
public IPv4 address**. Two AWS options:

**AWS Lightsail** (simplest):

1. Lightsail → Create instance → Linux/Unix → OS Only → **Ubuntu 24.04 LTS**.
2. Pick a plan with **1 GB RAM or more** (2 GB is more comfortable).
3. After it starts: Networking → **Create static IP** and attach it to the instance, so the
   address survives reboots.
4. Networking → IPv4 firewall: keep SSH (22) and HTTP (80), and **add HTTPS (443)**.

**AWS EC2**: launch Ubuntu 24.04 on `t3.small` (or `t3.micro` with the swap the setup script
adds), allocate an **Elastic IP** and associate it, and use a security group that allows inbound
22, 80 and 443.

Write down the server's public IP, for example `13.233.1.2`.

> Cost: a small instance is a few dollars a month (new AWS accounts usually get free credits).
> Check current prices. If you stop using it, delete the instance **and** release the static or
> Elastic IP: an unattached IP is billed.

## 2. Choose the address

The site needs a hostname for its certificate.

- **No domain? Use sslip.io.** It is free and needs no setup: `13-233-1-2.sslip.io` resolves to
  `13.233.1.2`. Let's Encrypt issues real certificates for it. Use your IP with dots replaced by
  dashes.
- **Own a domain?** Create an `A` record (for example `fw.yourdomain.com`) pointing at the IP,
  and wait until `nslookup fw.yourdomain.com` returns it.

The rest of this guide calls this `SITE`, for example `13-233-1-2.sslip.io`.

## 3. Prepare the server

Connect (Lightsail: the browser SSH button, or download its key), then run the setup script from
your repository. Replace `<you>` with your GitHub user name:

```bash
curl -fsSLO https://raw.githubusercontent.com/<you>/firewebhook/main/deploy/server-setup.sh
sudo bash server-setup.sh --site 13-233-1-2.sslip.io --email you@example.com --registry ghcr.io/<you>
```

(For a private repository, copy the file with `scp deploy/server-setup.sh ubuntu@13.233.1.2:`
instead.)

It installs Docker, adds 2 GB of swap, turns on the firewall (SSH, HTTP and HTTPS only), caps log
sizes, enables automatic security updates, and creates `/opt/firewebhook/.env.prod` with freshly
generated secrets.

**Copy `.env.prod` somewhere safe now** (a password manager): `sudo cat /opt/firewebhook/.env.prod`.
Without `SECRETS_ENCRYPTION_KEY`, the endpoint secrets in a restored backup cannot be decrypted.

Log out and back in, so your user can run Docker without sudo.

## 4. Create a deploy key

GitHub Actions logs in to the server with its own SSH key. On **your computer**:

```bash
ssh-keygen -t ed25519 -f firewebhook-deploy -N "" -C "github-actions-deploy"
```

Add the public half to the server (one line, appended):

```bash
ssh ubuntu@13.233.1.2 "cat >> ~/.ssh/authorized_keys" < firewebhook-deploy.pub
```

Record the server's host key, so Actions can tell it is talking to your server:

```bash
ssh-keyscan -H 13.233.1.2 > known_hosts.txt
```

## 5. Configure GitHub

In your repository: **Settings → Secrets and variables → Actions**.

| Kind | Name | Value |
|---|---|---|
| Secret | `DEPLOY_SSH_KEY` | The full contents of `firewebhook-deploy` (the private key) |
| Secret | `DEPLOY_KNOWN_HOSTS` | The contents of `known_hosts.txt` |
| Variable | `DEPLOY_HOST` | The server's IP, for example `13.233.1.2` |
| Variable | `SITE_URL` | `https://13-233-1-2.sslip.io` |
| Variable | `DEPLOY_USER` | Only if it is not `ubuntu` |

Then delete the local `firewebhook-deploy` and `known_hosts.txt` files.

The deploy job does nothing until `DEPLOY_HOST` is set, so CI stays green before you deploy.

## 6. Deploy

Push a commit to `main`, or go to **Actions → Deploy → Run workflow**. The workflow:

1. builds five images (api, worker, web, migrate, testreceiver) and pushes them to
   `ghcr.io/<you>/firewebhook-*`, tagged with the commit SHA and `latest`;
2. copies `compose.prod.yml`, `Caddyfile`, `deploy.sh` and `backup.sh` to `/opt/firewebhook`;
3. runs `bash deploy.sh <sha>` on the server: pull, start the database, apply migrations, start
   everything, and wait for every health check;
4. checks `SITE_URL/readyz` from the outside.

The first deploy takes a few minutes (image builds, then the certificate). Then open your
`SITE_URL`, create an account, and you are live.

## 7. Try it end to end

1. In the dashboard: create a project, then an endpoint with the URL
   `https://<SITE>/receiver/flaky/2` and event type `order.completed`.
2. Create an API key and send an event from your computer:

   ```bash
   curl https://<SITE>/v1/events \
     -H "Authorization: Bearer fwk_..." \
     -H "Idempotency-Key: demo-1" \
     -H "Content-Type: application/json" \
     -d '{"event_type":"order.completed","payload":{"order_id":"ord_1"}}'
   ```

3. Open Deliveries and watch it fail twice and succeed on the third attempt (about 40 seconds).

The demo receiver is public and only answers requests. Remove the `receiver` service from
`compose.prod.yml` if you do not want it.

## Day-to-day operations

Run these on the server in `/opt/firewebhook`. A shell alias saves typing:

```bash
alias fw='docker compose --env-file .env.prod -f compose.prod.yml'
fw ps                      # what is running, and health
fw logs -f api worker      # follow logs (JSON); add caddy, web, db ...
fw restart worker          # restart one service
```

### Rolling back

Every build stays in the registry under its commit SHA.

- **From GitHub**: Actions → Deploy → Run workflow → enter the SHA of the build to go back to.
  That skips building and redeploys that image.
- **On the server**: `bash deploy.sh <sha>`. The previous tag is saved in `.env.prod` as
  `PREVIOUS_IMAGE_TAG`.

Migrations only move forward, and all of them so far only add things (tables, indexes), so older
builds run fine against a newer schema. Keep it that way: a migration that removes or renames a
column needs a two-step release (stop using it first, remove it in a later release).

### Backups and restore

The `backup` service writes a compressed `pg_dump` to `/opt/firewebhook/backups` at start-up and
then daily, keeping 14 days. A backup on the same disk does not protect against losing the
server, so copy them off it regularly, for example from your computer:

```bash
scp 'ubuntu@13.233.1.2:/opt/firewebhook/backups/*.sql.gz' ./firewebhook-backups/
```

(Lightsail and EC2 disk snapshots are a good second layer.)

To restore a dump (this replaces the current data):

```bash
fw stop api worker
gunzip -c backups/firewebhook-<timestamp>.sql.gz | fw exec -T db psql -U firewebhook -d firewebhook -q -v ON_ERROR_STOP=1 > /dev/null
fw start api worker
```

To restore onto a new server, run steps 3–6 with the **same** `.env.prod` you saved, then
restore the dump.

### Monitoring (Prometheus and Grafana)

The production stack runs Prometheus (scrapes `api:9101` and `worker:9102` every 5 seconds,
keeps 15 days or 1 GB) and Grafana (the FireWebhook dashboard, provisioned from
`deploy/grafana`). Both are published on the server's **127.0.0.1 only**, so they are not
reachable from the internet, and no firewall port needs opening. Together they use about
300–500 MB of memory; each has a memory cap.

To view them, open an SSH tunnel from your computer. On Lightsail, download the default key
first (Account → SSH keys → Download), then:

```bash
ssh -i LightsailDefaultKey-ap-south-1.pem -N -L 3000:127.0.0.1:3000 -L 9090:127.0.0.1:9090 ubuntu@13.233.1.2
```

Leave it running, then open `http://localhost:3000` (Grafana: Dashboards → FireWebhook →
FireWebhook) and `http://localhost:9090` (Prometheus: Status → Target health should show both
targets `UP`). Viewing needs no login; editing uses the user `admin` and `GRAFANA_ADMIN_PASSWORD`
from `.env.prod` (default `admin`). Stop the tunnel with Ctrl+C.

Quick look without a tunnel, on the server:

```bash
fw exec web wget -qO- http://api:9101/metrics | grep firewebhook_ | head
```

### Load test the live site

The load test can run against the deployment, with deliveries going to the public demo
receiver. Run it from your computer:

```bash
go run ./cmd/loadtest -api https://13-233-1-2.sslip.io -receiver-url https://13-233-1-2.sslip.io/receiver/ok -no-wait -events 3000 -concurrency 20
```

- It creates a throwaway account (`loadtest-…@example.com`) and project in production.
- The API limits each project to `RATE_LIMIT_RPS` (50) requests a second, so 3,000 events take
  about a minute and the report shows rate-limited retries: that is the limiter working.
- `-no-wait` means the tool does not measure deliveries itself; watch them on the Grafana
  dashboard (delivery rate, success rate, latency, backlog).
- These numbers describe this deployment behind its rate limit, over the internet. Throughput
  benchmarks belong to a local run with `RATE_LIMIT_RPS=0` (`docs/benchmarks.md`).

## Troubleshooting

| Symptom | Likely cause and fix |
|---|---|
| The deploy job is skipped | `DEPLOY_HOST` is not set, or CI failed on that commit |
| `Permission denied (publickey)` in the deploy job | The public key is not in `~/.ssh/authorized_keys` for `DEPLOY_USER`, or the secret is not the whole private key (including the `BEGIN` and `END` lines) |
| `Host key verification failed` | `DEPLOY_KNOWN_HOSTS` does not match `DEPLOY_HOST`; run `ssh-keyscan -H <the same IP>` again |
| Pull fails with `denied` or `unauthorized` | The images were not pushed: check the "Build and push" jobs. `IMAGE_REGISTRY` in `.env.prod` must be `ghcr.io/<owner>` in lowercase |
| The browser shows a certificate error or no site | `fw logs caddy`: ports 80 and 443 must be open in the provider's firewall, and `SITE_ADDRESS` must resolve to this server. Let's Encrypt limits retries, so fix the cause before restarting repeatedly |
| `deploy.sh` times out waiting | A service is unhealthy: `fw ps`, then `fw logs <service>`. A typo in `.env.prod` shows up in the api or worker logs |
| The server is slow or containers restart | Out of memory: check `free -h`. The setup script adds swap; a 2 GB instance is the real fix |

## Security checklist

- Only ports 22, 80 and 443 are open; databases and metrics are on the private Docker network,
  and Prometheus and Grafana listen on 127.0.0.1 only (reach them through an SSH tunnel).
- SSH uses keys only (the default on Lightsail and EC2). The deploy key is dedicated to
  GitHub Actions and can be revoked by removing its line from `authorized_keys`.
- `.env.prod` is readable only by its owner and never committed.
- HTTPS everywhere, HSTS enabled, and session cookies are `Secure`, `HttpOnly` and
  `SameSite=Strict`.
- `APP_ENV=prod` makes the API refuse `ALLOW_LOCAL_DESTINATIONS`, so SSRF protection cannot be
  switched off by accident.
- The registry token used by the deploy is short-lived, travels over SSH stdin, and is logged out
  after each deploy.
