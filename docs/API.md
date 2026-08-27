# zexpense API

Base URL:

```text
http://localhost:8080
```

All application endpoints use the `/api` prefix. Requests other than registration and login require a JWT access token:

```http
Authorization: Bearer <access_token>
```

Tokens are valid for 24 hours. JSON errors use this shape:

```json
{"error":"error description"}
```

Money values are fixed decimal strings with at most two decimal places, for example `"75000.00"`. Responses always encode money as strings to avoid floating-point loss.

## Health

### `GET /health`

Checks the public gateway. Authentication is not required.

```json
{"status":"ok"}
```

## Authentication

### `POST /api/auth/register`

Creates a user and immediately returns an access token.

```json
{
  "email": "you@example.com",
  "password": "minimum-8-characters"
}
```

Rules:

- `email` must be valid and unique.
- `password` must contain 8–72 characters.

Response `201 Created`:

```json
{
  "access_token": "<jwt>",
  "token_type": "Bearer"
}
```

Possible errors: `400`, `409`, `500`.

### `POST /api/auth/login`

```json
{
  "email": "you@example.com",
  "password": "minimum-8-characters"
}
```

Response `200 OK`:

```json
{
  "access_token": "<jwt>",
  "token_type": "Bearer"
}
```

Possible errors: `400`, `401`, `500`.

## Transactions

Transaction shape:

```json
{
  "id": "733d5cf90f9f966456439a2bf99c6932",
  "user_id": "5af64e7ad60ce646905aad271906548e",
  "occurred_at": "2026-08-27T00:00:00Z",
  "kind": "expense",
  "amount": "75000.00",
  "description": "Lunch",
  "category_id": "2793312f480c9e37d07c7b88125b38fe",
  "source": "manual"
}
```

`kind` is `income` or `expense`. `source` is `manual` or `pdf`. `category_id` is omitted when no category is assigned.

### `GET /api/transactions`

Returns all transactions belonging to the authenticated user, newest first.

Response `200 OK`: array of transaction objects.

### `POST /api/transactions`

Creates a manual transaction.

```json
{
  "date": "2026-08-27",
  "kind": "expense",
  "amount": "75000.00",
  "description": "Lunch",
  "category_id": "2793312f480c9e37d07c7b88125b38fe"
}
```

Rules:

- `date` uses `YYYY-MM-DD`.
- `kind` is `income` or `expense`.
- `amount` must be positive and have at most two decimal places.
- `description` is optional, maximum 500 characters.
- `category_id` is optional.

Response `201 Created`: the created transaction.

### `PUT /api/transactions/{id}`

Fully replaces the editable transaction fields using the same payload as create. It works for both manual and PDF-imported transactions; `source` does not change.

Response `200 OK`: the updated transaction. Returns `404` when the transaction does not belong to the user or does not exist.

### `DELETE /api/transactions/{id}`

Deletes a transaction owned by the authenticated user.

Response `204 No Content`. Returns `404` when not found.

## Categories

Category shape:

```json
{
  "id": "2793312f480c9e37d07c7b88125b38fe",
  "name": "Coffee",
  "kind": "expense",
  "created_at": "2026-08-27T15:42:31Z"
}
```

### `GET /api/categories`

Returns the user's categories. On first access, zexpense creates these defaults:

- Income: `Salary`, `Other Income`
- Expense: `Food`, `Transport`, `Bills`, `Shopping`

Response `200 OK`: array of category objects.

### `POST /api/categories`

```json
{
  "name": "Coffee",
  "kind": "expense"
}
```

`name` must contain 1–60 characters. `kind` is `income` or `expense`. The combination of user, name, and kind must be unique.

Response `201 Created`: the created category. Returns `409` for a duplicate.

### `PUT /api/categories/{id}`

Fully replaces `name` and `kind` using the create payload.

Response `200 OK`: the updated category. Returns `404` when not found or when the new name conflicts.

### `DELETE /api/categories/{id}`

Response `204 No Content`. Existing transactions keep their stored `category_id`; cross-service foreign keys are intentionally not used.

## BCA statement imports

Import shape:

```json
{
  "id": "9ad987b394e3fe571012d7e666276e0f",
  "filename": "statement.pdf",
  "status": "queued",
  "created_at": "2026-08-27T16:00:00Z"
}
```

Status is `queued`, `completed`, or `failed`. Failed imports also include `error`.

### `POST /api/imports`

Uploads a BCA e-Statement using `multipart/form-data`:

```bash
curl http://localhost:8080/api/imports \
  -H "Authorization: Bearer $ZEXPENSE_TOKEN" \
  -F statement=@statement.pdf
```

Rules:

- Form field name must be `statement`.
- File extension and content must be PDF.
- Maximum size is 20 MiB.

Response `202 Accepted`: the queued import. Parsing runs asynchronously. The original PDF is removed after successful parsing; failed files remain available locally for diagnosis.

### `GET /api/imports`

Returns the authenticated user's imports, newest first. Poll this endpoint to observe import status.

Imported transactions may appear shortly after status becomes `completed` because ledger and report consumers process events independently.

## Reports

### `GET /api/reports/monthly?month=YYYY-MM`

Returns the event-driven monthly projection. When `month` is omitted, the current month is used.

```json
{
  "month": "2026-08",
  "income": "5000000.00",
  "expense": "1750000.00",
  "balance": "3250000.00"
}
```

The report is eventually consistent and can briefly lag behind transaction writes.

Possible errors: `400` for an invalid month and `500` when the projection cannot be read.

## Quick start

```bash
curl -s http://localhost:8080/api/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"email":"you@example.com","password":"change-me-now"}'

export ZEXPENSE_TOKEN='paste-access-token-here'

curl -s http://localhost:8080/api/transactions \
  -H "Authorization: Bearer $ZEXPENSE_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"date":"2026-08-27","kind":"expense","amount":"75000.00","description":"Lunch"}'
```
