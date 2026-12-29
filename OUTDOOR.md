# Outdoor Classroom API

A second website served by this backend, under `/api/v1/outdoor`. It does not change chess routes or tables.

## What was added
- Files named `outdoor*` in `internal/`, plus `cmd/outdoor-setup` and `outdoor-compose.yml`.
- Two small edits: `internal/api/v1/routes.go` (registers the routes) and
  `internal/store/gormstore.go` (creates the `oc_` tables).
- Staff accounts are in `oc_admins`, not `users`. Logins do not cross between the two websites.

## Endpoints
- Public: `GET /content/{name}`, `/events`, `/albums`, `/albums/{slug}`
- Login: `POST /auth/login`, `/auth/refresh`, `/auth/logout`
- Staff: `/admin/events`, `/admin/event-pictures`, `/admin/albums`, `/admin/photos` (see `internal/api/v1/outdoor_routes.go`)

## Setting up a real server
1. Deploy as usual (the `oc_` tables are created on start).
2. Once: `go run ./cmd/outdoor-setup seed`, then `go run ./cmd/outdoor-setup admin name@example.com`
   (run the same command again to change a password).
3. Photos use the existing R2 settings. Also set `OUTDOOR_MEDIA_URL` to the bucket's public address,
   or uploads fail.
4. The website reaches the API through its own address (a proxy), so no CORS change is needed.

## Known limits
- R2 uploads have not been tried (no keys on the laptop; disk storage was tested).
- 5 wrong passwords lock that email for 15 minutes, so anyone who knows a staff email can lock it.
  The count is per server and resets on restart.
