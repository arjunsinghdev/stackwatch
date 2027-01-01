# Stackwatch

**Know which accounts are ready to buy, from the jobs they post.**

When a company posts *"Founding Account Executive"*, it is about to buy a CRM, a dialer and a sales-engagement tool. When a job post asks for *"Snowflake and dbt"*, its data stack just changed. When it opens 8 marketing roles in two weeks, budget is moving.

Stackwatch watches the public job boards of the companies you sell to and turns new postings into signals your sales team can act on, sent to Slack.

![Stackwatch dashboard](docs/dashboard.jpg)

**Try it without installing anything:** [arjunsinghdev.github.io/stackwatch](https://arjunsinghdev.github.io/stackwatch/) reads any company's job board in your browser and shows its stack, growing teams and key hires. It runs the same Go code as the server, compiled to WebAssembly (`cmd/check`, `site/`).

## What it finds

| Signal | Example |
|---|---|
| **New technology** | `Acme started mentioning Gong` with the sentence from the job post as evidence. Fires only the first time a company mentions a tool. |
| **Key hire** | `hiring: SDR / BDR`, `Founding / first hire`, `Sales leadership`, `RevOps`, `Data engineering`, `Security`… |
| **Team growth** | `opened 8 Marketing roles in 14 days`, raised only when the new roles are a large share of that team's openings. |

It also builds a **technology profile** of each company from all of its open roles: 130+ tools across CRM, sales tools, marketing, data, cloud, security and finance.

## How it works

```
Greenhouse / Lever / Ashby public job-board APIs
        │   concurrent pollers (every 6h by default)
        ▼
  diff against last poll ── new jobs, closed jobs
        │
        ▼
  signal extractor ── technologies (word-boundary rules), role categories, growth spikes
        │
        ├── SQLite (single file)
        ├── REST API + dashboard
        └── Slack / JSON webhooks
```

- **One static Go binary.** The dashboard is embedded. The pure-Go SQLite driver means no CGO and no database server.
- **Polite polling.** It uses the vendors' public board APIs, the same ones careers pages are built on, at most once a minute (default every 6 hours).
- **First poll is a baseline.** Importing a board builds the profile without flooding you with year-old "news". Only recent roles become signals.
- **Boards that go away.** If a board answers 404 for 3 days after its last good sync (the company deleted it or changed ATS), its jobs are closed. They reopen if it comes back.

## Run it

**Go**

```bash
go run ./cmd/stackwatch serve
# open http://localhost:8080 and watch "stripe", "ramp" or "palantir"
```

**Docker**

```bash
docker compose up --build
```

**Kubernetes**

```bash
docker build -t ghcr.io/arjunsinghdev/stackwatch:0.1.0 .
kubectl apply -k deploy/k8s
kubectl -n stackwatch port-forward svc/stackwatch 8080:80
```

CI builds the image, starts a [kind](https://kind.sigs.k8s.io/) cluster, deploys these manifests and smoke-tests the Service on every push.

### Configuration

| Variable | Default | |
|---|---|---|
| `STACKWATCH_ADDR` | `:8080` | listen address |
| `STACKWATCH_DB` | `stackwatch.db` | SQLite file |
| `STACKWATCH_POLL_INTERVAL` | `6h` | `0` turns the scheduler off |
| `STACKWATCH_API_KEY` | | if set, `/api` needs `Authorization: Bearer <key>` |
| `STACKWATCH_SEED` | | companies to watch on start, e.g. `greenhouse:stripe,ashby:ramp` |

## API

```
GET    /api/companies                 tracked companies with counts
POST   /api/companies                 {"board":"stripe","ats":"auto","name":"Stripe"}
DELETE /api/companies/{id}
GET    /api/companies/{id}/stack      technology profile
POST   /api/companies/{id}/poll       poll one company now
POST   /api/poll                      poll everything (async)
GET    /api/signals?kind=&company=&since=168h&limit=&before=
GET    /api/signals.csv               same filters, as CSV for your CRM
GET    /api/webhooks · POST {"url": "..."} · DELETE /api/webhooks/{id}
GET    /api/stats · /healthz · /readyz
```

## CLI

```bash
stackwatch add greenhouse stripe "Stripe"   # check a board and start watching it
stackwatch poll                             # one pass, then exit (for cron)
stackwatch serve                            # dashboard + API + scheduler
```

## Development

```bash
go test ./...    # unit tests + an end-to-end test against fake job boards and a fake Slack
```

## Roadmap

- Accounts and workspaces, so it can run as a hosted product
- More ATS sources (Workable, SmartRecruiters, Recruitee), and careers pages without an ATS
- Push signals into HubSpot and Salesforce, not only Slack
- Customer-defined signals ("tell me when anyone hires for Snowflake")
- LLM summaries of what a batch of roles says about a company's plans

## Support

Stackwatch is free and open source. If it saves you time, you can tip me with [PayPal](https://paypal.me/ArjunSingh437), or with UPI from India (`arjunonline17@okhdfcbank`). It's completely optional.

## License

[AGPL-3.0](LICENSE): free to self-host and modify; if you offer a modified version as a hosted service, you must publish your changes.
