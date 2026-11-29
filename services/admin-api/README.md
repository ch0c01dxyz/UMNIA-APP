# Admin API

`GET /healthz` returns 204 while HTTP is serving. `GET /readyz` returns 204 when a live query confirms the expected Admin database and runtime role, or 503 on failure. The service exposes only these operational probes.

## Windows Compose

Run `docker compose -f deploy/windows/compose.yml up --build -d --wait admin-api` from the repository root. Set `UMNIA_ADMIN_DB_PASSWORD` to the password provisioned for the Admin runtime role. Probe `http://127.0.0.1:8081/readyz`. Only the Admin API and its database join the admin network.

## Native Linux

Provision PostgreSQL with `deploy/linux/configure-postgres.sh`. Build from `services/admin-api` with `go build -o admin-api .` and install the binary as `/usr/local/bin/admin-api`. Create `/etc/umnia/admin-api.env` owned by root with mode 0600. Set `PGPASSWORD` to the provisioned Admin runtime password. The unit connects to PostgreSQL on loopback by default. Set `PGPORT` for a non-default database port. The database and role are fixed to `umnia_admin`.

Install `deploy/linux/umnia-admin-api.service` under `/etc/systemd/system/`, run `systemctl daemon-reload`, then `systemctl enable --now umnia-admin-api`. Check `systemctl is-active umnia-admin-api` and `curl -f http://127.0.0.1:8081/readyz`.
