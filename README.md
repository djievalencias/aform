# aform

A lightweight Airtable Forms clone built with Go. Create forms, share public links, collect submissions, and export as CSV.

**Tech stack:** Go (Gin), PostgreSQL, Redis, RabbitMQ, AWS S3, AWS Secrets Manager, Prometheus, Nginx, systemd


## Architecture

```
                    ┌─────────┐
  Browser ────────► │  Nginx  │
                    └────┬────┘
                         │
                    ┌────▼────┐     ┌─────────┐
                    │ Go Web  │────►│  Redis   │  (sessions)
                    │ Server  │     └─────────┘
                    └────┬────┘
                         │ publish
                    ┌────▼──────┐
                    │ RabbitMQ  │
                    └────┬──────┘
                         │ consume
                    ┌────▼────┐     ┌──────────┐
                    │ Go      │────►│PostgreSQL│  (forms, submissions)
                    │ Worker  │     └──────────┘
                    └─────────┘
```

**How it works:**

1. The **web server** (Gin) handles all HTTP requests — admin panel, public forms, static files
2. When a respondent submits a form, the server publishes the submission as JSON to a **RabbitMQ** queue and immediately returns a "Thank You" page
3. A separate **worker** process consumes from the queue and writes submissions to **PostgreSQL**
4. Admin sessions are stored in **Redis** with a 24-hour TTL
5. **Nginx** sits in front as a reverse proxy and serves static files directly

This architecture decouples the public-facing response time from database write latency.

## Features

- **Admin panel** — create/edit/delete forms, manage questions, view submissions
- **Form builder** — text, textarea, radio, checkbox, dropdown, file upload question types
- **Public forms** — shareable `/f/:slug` URLs, no login required for respondents
- **Image uploads** — file question type with automatic image compression (JPEG, PNG, GIF, WebP), max 2MB
- **S3 storage** — upload files to AWS S3 or S3-compatible endpoints (MinIO, DigitalOcean Spaces), supports public and private (presigned URL) asset modes
- **AWS Secrets Manager** — each service (database, cache, queue) independently loads its own connection URL from a separate AWS secret
- **Prometheus monitoring** — HTTP request duration metrics exposed on a separate port (default `:9091`)
- **Async processing** — submissions go through RabbitMQ for decoupled processing
- **CSV export** — download all submissions for a form
- **Session auth** — admin sessions stored in Redis with 24h TTL

## Prerequisites

- Ubuntu 22.04 (EC2 instance)
- Go 1.21+
- PostgreSQL 15+
- Redis 7+
- RabbitMQ 3.12+

## Setup on Ubuntu EC2

### 1. Install Go

```bash
# Download and install Go
curl -OL https://go.dev/dl/go1.22.5.linux-amd64.tar.gz
sudo tar -C /usr/local -xzf go1.22.5.linux-amd64.tar.gz
echo 'export PATH=$PATH:/usr/local/go/bin' >> ~/.bashrc
source ~/.bashrc

# Verify
go version
```

### 2. Install services

```bash
sudo apt update
sudo apt install -y postgresql redis-server rabbitmq-server

# Verify all three are running
sudo systemctl status postgresql redis-server rabbitmq-server
```

### 3. Create database and user

```bash
sudo -u postgres createuser aform --pwprompt
# Enter password: aform

sudo -u postgres createdb aform --owner=aform
```

### 4. Clone and configure

```bash
cd /opt
sudo mkdir aform && sudo chown $USER:$USER aform
# Copy the aform source code into /opt/aform
cd /opt/aform

cp .env.example .env
# Edit .env — update DATABASE_URL password and SESSION_KEY at minimum
nano .env
```

### 5. Run database migrations

```bash
# Load environment variables
set -a && source .env && set +a

psql "$DATABASE_URL" -f migrations/001_init.sql
```

You should see output like:
```
CREATE TABLE
CREATE TABLE
CREATE TABLE
CREATE TABLE
CREATE TABLE
CREATE INDEX
...
```

### 6. Install Go dependencies and build

```bash
go mod tidy
go build -o bin/server ./cmd/server
go build -o bin/worker ./cmd/worker
go build -o bin/seed ./cmd/seed
```

### 7. Seed the admin user

```bash
# Uses ADMIN_EMAIL and ADMIN_PASSWORD from .env
set -a && source .env && set +a
./bin/seed
```

Expected output:
```
Admin user created: admin@aform.local
```

### 8. Run (manual test)

Open two terminal sessions:

**Terminal 1 — Web server:**
```bash
cd /opt/aform
set -a && source .env && set +a
./bin/server
```

**Terminal 2 — Worker:**
```bash
cd /opt/aform
set -a && source .env && set +a
./bin/worker
```

Visit `http://<your-ec2-ip>:8080/admin/login` in your browser.

## Setting Up systemd Services

Once you've verified the app works manually, set up systemd to manage both processes.

**/etc/systemd/system/aform-server.service**
```ini
[Unit]
Description=aform web server
After=network.target postgresql.service redis.service rabbitmq-server.service

[Service]
User=aform
WorkingDirectory=/opt/aform
EnvironmentFile=/opt/aform/.env
ExecStart=/opt/aform/bin/server
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
```

**/etc/systemd/system/aform-worker.service**
```ini
[Unit]
Description=aform submission worker
After=network.target postgresql.service rabbitmq-server.service

[Service]
User=aform
WorkingDirectory=/opt/aform
EnvironmentFile=/opt/aform/.env
ExecStart=/opt/aform/bin/worker
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
```

```bash
# Create a system user for aform
sudo useradd --system --home /opt/aform --shell /usr/sbin/nologin aform
sudo chown -R aform:aform /opt/aform

# Enable and start
sudo systemctl daemon-reload
sudo systemctl enable --now aform-server aform-worker

# Check status
sudo systemctl status aform-server
sudo systemctl status aform-worker

# View logs
sudo journalctl -u aform-server -f
sudo journalctl -u aform-worker -f
```

## Setting Up Nginx

```bash
sudo apt install -y nginx
```

Create **/etc/nginx/sites-available/aform**:
```nginx
server {
    listen 80;
    server_name _;

    location /static/ {
        alias /opt/aform/static/;
        expires 7d;
    }

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

```bash
sudo ln -s /etc/nginx/sites-available/aform /etc/nginx/sites-enabled/
sudo rm /etc/nginx/sites-enabled/default
sudo nginx -t
sudo systemctl restart nginx
```

Now visit `http://<your-ec2-ip>` (port 80, no need to specify 8080).

## Verification Checklist

After deployment, verify each component is working:

- [ ] **PostgreSQL** — `sudo systemctl status postgresql` shows active
- [ ] **Redis** — `redis-cli ping` returns `PONG`
- [ ] **RabbitMQ** — `sudo rabbitmqctl status` shows running
- [ ] **aform-server** — `sudo systemctl status aform-server` shows active
- [ ] **aform-worker** — `sudo systemctl status aform-worker` shows active
- [ ] **Nginx** — `curl -I http://localhost` returns `200`
- [ ] **Login** — visit `/admin/login`, log in with seed credentials
- [ ] **Create form** — create a form, add questions of different types
- [ ] **Publish** — publish the form, open the public link
- [ ] **Submit** — fill out the public form, see "Thank You" page
- [ ] **RabbitMQ processed** — `sudo rabbitmqctl list_queues` shows `submissions 0` (worker consumed it)
- [ ] **View submissions** — check submissions appear in admin panel
- [ ] **CSV export** — download CSV and verify data matches

## UI Testing Walkthrough

Once the server and worker are running, walk through these steps in your browser to verify every page works correctly.

### Step 1 — Login

1. Open `http://<your-ip>:8080/admin/login`
2. Enter email: `admin@aform.local`, password: `changeme123`
3. Click **Sign In**
4. **Verify:** You are redirected to the dashboard

### Step 2 — Dashboard (empty state)

1. You should see the dashboard with the heading "Your Forms"
2. If this is a fresh install, you'll see an empty state message
3. **Verify:** The nav bar shows your email and a "Sign Out" button

### Step 3 — Create a new form

1. Click **New Form** on the dashboard
2. Enter a title (e.g. "Customer Feedback Survey") and an optional description
3. Click **Create Form**
4. **Verify:** You are redirected to the form edit page

### Step 4 — Add questions

1. On the form edit page, scroll to the "Add Question" section
2. Add a **text** question: set type to "Text", label to "Full Name", check "Required field", click **Add Question**
3. Add a **textarea** question: type "Textarea", label "Comments"
4. Add a **radio** question: type "Radio", label "Rating", enter options (one per line): `Good`, `Average`, `Poor`
5. Add a **dropdown** question: type "Dropdown", label "Department", enter options: `Engineering`, `Marketing`, `Sales`
6. Add a **checkbox** question: type "Checkbox", label "Interests", enter options: `Frontend`, `Backend`, `DevOps`
7. **Verify:** All five questions appear in the question list with their type badges (text, textarea, radio, dropdown, checkbox) and the "Required" badge on the first question

### Step 5 — Publish the form

1. Click the **Publish** button in the header
2. **Verify:** The badge changes from "Draft" (gray) to "Live" (green) and an "Open Public Link" button appears
3. Note the public URL shown as `/f/<slug>` next to the badge

### Step 6 — Fill out the public form

1. Click **Open Public Link** (or open `/f/<slug>` in an incognito window)
2. The public form page should display the form title, description, and all questions
3. Fill in all fields — enter text, select a radio option, pick a dropdown value, check some checkboxes
4. Click **Submit**
5. **Verify:** You see the "Thank You" page with a checkmark icon and success message

### Step 7 — View submissions

1. Go back to the admin panel → open the form → click **Responses** (or navigate to `/admin/forms/<id>/submissions`)
2. **Verify:** The submissions table shows one row with the data you just entered, with columns matching your question labels

### Step 8 — Export CSV

1. On the submissions page, click **Export CSV**
2. A `.csv` file downloads
3. **Verify:** Open the CSV — it should have headers matching your question labels and one data row with the submitted answers

### Step 9 — Update form details

1. Go back to the form edit page
2. Change the title or description in the "Details" card
3. Click **Save Details**
4. **Verify:** The page reloads with the updated title

### Step 10 — Unpublish and delete

1. Click **Unpublish** — the badge should change back to "Draft"
2. Open the public link again — it should show an error that the form is not available
3. To delete: scroll to "Danger Zone", click **Delete Form**, confirm the dialog
4. **Verify:** You are redirected to the dashboard and the form is gone

## Default Credentials

- Email: `admin@aform.local`
- Password: `changeme123`

Change these in `.env` before running the seed script in production.

## Project Structure

```
aform/
├── cmd/
│   ├── server/main.go          # Web server entry point (Gin)
│   ├── worker/main.go          # RabbitMQ consumer → writes to PostgreSQL
│   └── seed/main.go            # Creates default admin user
├── internal/
│   ├── config/config.go        # Loads configuration from environment variables
│   ├── database/postgres.go    # PostgreSQL connection and migration runner
│   ├── cache/redis.go          # Redis session store
│   ├── queue/rabbitmq.go       # RabbitMQ publish/consume
│   ├── models/models.go        # Data structs: Admin, Form, Question, Submission, Answer
│   ├── handlers/
│   │   ├── admin.go            # Admin panel handlers (dashboard, forms, submissions)
│   │   ├── auth.go             # Login/logout handlers
│   │   └── form.go             # Public form display and submission
│   ├── middleware/
│   │   └── auth.go             # Session check middleware
│   ├── services/
│   │   ├── form.go             # Form and question CRUD
│   │   ├── submission.go       # Submission persistence and retrieval
│   │   └── csv.go              # CSV export
│   ├── storage/
│   │   ├── s3.go               # AWS S3 upload/storage
│   │   └── image.go            # Image compression utility
│   └── monitoring/
│       ├── prometheus.go       # Prometheus metrics server
│       ├── metrics.go          # HTTP request duration metrics
│       └── middleware.go       # Prometheus middleware for Gin
├── migrations/
│   └── 001_init.sql            # Database schema
├── templates/
│   ├── admin/                  # Admin panel HTML templates
│   └── public/                 # Public form and thank-you page
├── static/css/style.css        # Stylesheet
├── .env.example                # Environment variable template
├── go.mod
└── go.sum
```


How does a startup with limited funding be able to ship things fast?

That question got answered yesterday in a session from Dash Electric. Indra Norahman, their Head of Product and
Engineering, put it simply: at Gojek the question was "how do we survive 10K RPS?". At Dash it's "how do we survive 
the next investor decision?". Different scales, different solutions.

That's why when Riz, Fakhri, and I were working on a lightweight form builder in Go, we made decisions with that in
mind. Using trunk-based development across dev, staging, and prod means bugs get caught where they're cheap to fix,
not in prod where they cost you users and money. The CI/CD pipeline means nobody is manually SSHing into a server at
midnight hoping they remember the right commands like the previous mistake I made during the last challenge. A
pipeline makes speed and cost problems smaller. Faster deployments, fewer human errors, and problems caught early.

Besides speed, since we had limited funding we had to keep cost in mind too. A bot was scanning our endpoints
mid-project, generating unique paths with every request. Each unique path became a new metric series in our
observability platform. Nobody noticed until the bill reached $6k. We moved to self-hosted observability and set up
billing alarms. That stopped the bleeding. But it was reactive, not preventive. The damage was already done because we
had no visibility until it was too late.

That's why if I had two more weeks on Aform, I'd build a cost monitoring dashboard showing the cost per click. Because
the $6k lesson wasn't about the money. It was about not having visibility until the damage was already done.

If you want to see how we built Aform with speed and cost in mind: https://valen-aform-architecture.devopsinstitute.id