# zexpense

Expense tracker built as a small microservices lab: manual income/expense, custom categories, BCA PDF statement imports, and event-driven monthly reports.

## Services

| Service | Responsibility |
|---|---|
| gateway | Public API, JWT validation, routing |
| auth | Registration and login |
| ledger | Manual and imported transactions |
| category | Default and custom categories |
| importer | Secure PDF upload and import status |
| parser | BCA text extraction and parsing |
| report | Event-driven monthly projection |

PostgreSQL provides one database per stateful service. NATS JetStream carries statement and transaction events. Uploaded PDFs are deleted after parsing succeeds.

## Run

```bash
cp .env.example .env
# Replace JWT_SECRET in .env, then:
docker compose up --build
```

The web app is available at `http://localhost:3000`. The public API is available at `http://localhost:8080/api`.

Full endpoint documentation: [`docs/API.md`](docs/API.md).

Postman collection: [`docs/zexpense.postman_collection.json`](docs/zexpense.postman_collection.json).

## Try it

Register:

```bash
curl -s http://localhost:8080/api/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"email":"you@example.com","password":"change-me-now"}'
```

Copy `access_token` from the response:

```bash
export ZEXPENSE_TOKEN='paste-token-here'
```

Create a manual expense:

```bash
curl -s http://localhost:8080/api/transactions \
  -H "Authorization: Bearer $ZEXPENSE_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"date":"2026-08-27","kind":"expense","amount":"75000.00","description":"Lunch"}'
```

Create and list categories:

```bash
curl -s http://localhost:8080/api/categories \
  -H "Authorization: Bearer $ZEXPENSE_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"name":"Coffee","kind":"expense"}'

curl -s http://localhost:8080/api/categories \
  -H "Authorization: Bearer $ZEXPENSE_TOKEN"
```

Upload a BCA e-Statement:

```bash
curl -s http://localhost:8080/api/imports \
  -H "Authorization: Bearer $ZEXPENSE_TOKEN" \
  -F statement=@statement.pdf
```

Read the monthly projection:

```bash
curl -s 'http://localhost:8080/api/reports/monthly?month=2026-08' \
  -H "Authorization: Bearer $ZEXPENSE_TOKEN"
```

## Check

```bash
go test ./...
docker compose config --quiet
```

The BCA parser handles debit (`DB`), unmarked credit, fractional rupiah, optional balance columns, and duplicate imports. Keep real statements in the ignored `pdf/` directory.
