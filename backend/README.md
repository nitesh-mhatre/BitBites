# BitBites Backend

Go HTTP API for the BitBites auth milestone.

## Run

```bash
go run ./cmd/bitbites-server
```

The server listens on `:8080` by default. Override with:

```bash
BITBITES_ADDR=:8081 go run ./cmd/bitbites-server
```

Auth data is stored at `backend/data/auth.json` by default.

## Auth API

- `GET /api/auth/bootstrap` returns `{ "needsAdmin": true }` when no users exist.
- `POST /api/auth/register` creates the first admin user. After setup, this endpoint requires an admin bearer token to create additional users.
- `POST /api/auth/login` returns `{ token, user }`.
- `GET /api/auth/me` returns the current user for a bearer token.
- `POST /api/auth/logout` revokes the current bearer token.
