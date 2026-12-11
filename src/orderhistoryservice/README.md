# orderhistoryservice

Stores completed orders in PostgreSQL and serves a shopper's past orders.

| Method | Path                      | Caller            |
|--------|---------------------------|-------------------|
| POST   | `/orders`                 | `checkoutservice` |
| GET    | `/orders?user_id=<id>`    | `frontend`        |
| GET    | `/_healthz`               | probes            |

Configuration: `PORT` (default `8080`), `POSTGRES_HOST`, `POSTGRES_PORT` (default `5432`),
`POSTGRES_DB`, `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_SSLMODE` (default `prefer`).
The `orders` table is created on startup.
