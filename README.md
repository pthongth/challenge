# Backend Challenge — User Management API

# Setup

## Run

```bash
make up      # whole stack in Docker: REST :8080, gRPC :50051, MongoDB :27017
```

Or run the API on the host against a dockerised MongoDB:

```bash
make dev
```

Check it: `curl http://localhost:8080/health`

## Test

```bash
make test        # all unit tests, no database needed
make coverage    # + per-function summary and coverage.html
```

## Other commands

| Command | Does |
|---|---|
| `make build` | compile to `bin/api` |
| `make proto` | regenerate gRPC code from `proto/` (needs `protoc` + plugins) |
| `make swagger` | regenerate the OpenAPI spec into `docs/swagger` (needs `swag`) |
| `make down` | stop the Docker stack and remove volumes |

## Configuration

Set in [.env](.env), which both `docker compose` and `make` read.

| Variable | Default | Meaning |
|---|---|---|
| `JWT_SECRET` | — **required** | HS256 signing secret |
| `JWT_TTL` | `15m` | access-token lifetime |
| `MONGO_URI` | `mongodb://localhost:27017` | MongoDB connection string |
| `MONGO_DB` | `backend_challenge` | database name |
| `HTTP_ADDR` | `:8080` | REST listen address |
| `GRPC_ADDR` | `:50051` | gRPC listen address (empty disables gRPC) |

---

# API

Base URL `http://localhost:8080`. Bodies are JSON; errors are `{"error": "<message>"}`.

A generated OpenAPI 2.0 spec lives in [docs/swagger/swagger.json](docs/swagger/swagger.json) / [swagger.yaml](docs/swagger/swagger.yaml) — import it into Postman, Insomnia, or [editor.swagger.io](https://editor.swagger.io). Regenerate with `make swagger`.

## JWT

1. `POST /api/v1/auth/login` returns `access_token` — HS256-signed, subject = user ID, carries `email`, `iss`, `iat`, `exp` (15 minutes by default).
2. Send it as `Authorization: Bearer <access_token>` on every `/api/v1/users*` request.
3. The middleware verifies signature, expiry and issuer, and pins the algorithm to HS256 — `alg: none` and algorithm-substitution tokens are rejected. Missing or invalid tokens get `401`.

```bash
TOKEN=$(curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"alice@example.com","password":"supersecret1"}' | jq -r .access_token)

curl -H "Authorization: Bearer $TOKEN" http://localhost:8080/api/v1/users
```

## Endpoints

| Method | Path | Auth | Description |
|---|---|---|---|
| POST | `/api/v1/auth/register` | — | Register a new user |
| POST | `/api/v1/auth/login` | — | Login, returns JWT |
| POST | `/api/v1/users` | JWT | Create user (same rules as register) |
| GET | `/api/v1/users` | JWT | List all users |
| GET | `/api/v1/users/{id}` | JWT | Fetch user by ID |
| PUT/PATCH | `/api/v1/users/{id}` | JWT | Update name and/or email |
| DELETE | `/api/v1/users/{id}` | JWT | Delete user |
| GET | `/health` | — | Liveness probe |

## Register

```bash
curl -X POST http://localhost:8080/api/v1/auth/register \
  -H "Content-Type: application/json" \
  -d '{"name":"Alice Wonder","email":"alice@example.com","password":"supersecret1"}'
```

`201 Created`

```json
{"id":"6a8b9b1995a65939cb26ba72","name":"Alice Wonder","email":"alice@example.com","created_at":"2026-08-24T01:15:05.394Z"}
```

Rules: `name` required (≤100 chars); `email` required and well-formed, stored lower-cased and unique; `password` 8–72 characters. Validation failures return `400` naming the field, duplicate email returns `409 {"error":"email already exists"}`. No endpoint ever returns the password hash.

## Login

```bash
curl -X POST http://localhost:8080/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"alice@example.com","password":"supersecret1"}'
```

`200 OK`

```json
{
  "access_token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9....",
  "token_type": "Bearer",
  "expires_at": "2026-08-24T08:30:05+07:00",
  "user": {"id":"6a8b9b1995a65939cb26ba72","name":"Alice Wonder","email":"alice@example.com","created_at":"2026-08-24T01:15:05.394Z"}
}
```

Unknown email and wrong password both return `401 {"error":"invalid email or password"}`, so the API never reveals which emails are registered.

## User CRUD

All of these need `Authorization: Bearer $TOKEN`; without it they return `401 {"error":"missing or malformed Authorization header"}`.

```bash
# List → 200 [ {...}, ... ]
curl -H "Authorization: Bearer $TOKEN" http://localhost:8080/api/v1/users

# Get by ID → 200 / 404 (unknown) / 400 (malformed id)
curl -H "Authorization: Bearer $TOKEN" http://localhost:8080/api/v1/users/6a8b9b1995a65939cb26ba72

# Update, partial: name and/or email → 200 with the updated user
curl -X PATCH http://localhost:8080/api/v1/users/6a8b9b1995a65939cb26ba72 \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"name":"Alice Updated"}'

# Delete → 204 No Content
curl -X DELETE -H "Authorization: Bearer $TOKEN" http://localhost:8080/api/v1/users/6a8b9b1995a65939cb26ba72
```

## gRPC

Contract: [proto/user/v1/user.proto](proto/user/v1/user.proto). `CreateUser` is public (mirrors registration); `GetUser` requires `authorization: Bearer <jwt>` metadata, enforced by a unary interceptor.

```bash
go run ./examples/grpcclient -addr localhost:50051 -token "$TOKEN"
```

```
CreateUser -> id=6a8b9b4195a65939cb26ba75 name="gRPC Demo" email=grpc-demo@example.com
GetUser without token -> code=Unauthenticated (expected Unauthenticated)
GetUser with token -> id=6a8b9b4195a65939cb26ba75 name="gRPC Demo" created_at=2026-08-24T01:15:45Z
```

## Logs

Every request is logged with method, path, status and execution time, and a background goroutine logs the user count every 10 seconds (structured JSON via `log/slog`):

```json
{"level":"INFO","msg":"http request","method":"POST","path":"/api/v1/auth/register","status":201,"duration":"56.5584ms"}
{"level":"INFO","msg":"total users in database","count":1}
```

---

# Design decisions

## Project layout

```
cmd/api/                     composition root: wiring, graceful shutdown
internal/
  core/                      ← the hexagon (no framework imports)
    domain/                  User entity, domain errors
    port/                    UserRepository, TokenProvider, UserService interfaces
    service/                 use-cases: register, login, CRUD, validation
  adapter/
    handler/httpapi/         inbound: REST handlers, router, auth+logging middleware
    handler/grpcapi/         inbound: gRPC server, auth interceptor, generated pb
    storage/mongodb/         outbound: repository using the official driver v2
    auth/jwt/                outbound: HS256 token provider (golang-jwt/v5)
  worker/                    background user-count logger
  config/                    env configuration
proto/user/v1/user.proto     gRPC contract
examples/grpcclient/         runnable gRPC client demo
```