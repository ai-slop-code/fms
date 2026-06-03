# Deployment — environment variables

The FMS binary is configured entirely through environment variables, read once
at startup by `backend/internal/config`. In `production` the service refuses to
boot if a required secret is missing.

| Env var | Required | Default | Notes |
| --- | --- | --- | --- |
| `FMS_ENV` | no | `development` | `development` \| `production`. |
| `FMS_HTTP_ADDR` | no | `:8080` | Listen address. |
| `FMS_DATA_DIR` | no | `./data` | Root for `control.db`, tenants, working dir. |
| `FMS_MASTER_KEY` | **prod only** | — | base64 32-byte KEK. Never logged. |
| `FMS_LOG_LEVEL` | no | `info` | `debug` \| `info` \| `warn` \| `error`. |
| `FMS_OTEL_EXPORTER_OTLP_ENDPOINT` | no | _empty_ | When empty, telemetry is a no-op. |
| `FMS_OTEL_SERVICE_NAME` | no | `fms` | Resource attribute. |
| `FMS_IDLE_TIMEOUT` | no | `15m` | Session/tenant idle close (consumed in 02). |

See `deploy/docker-compose.yml` for a runnable skeleton. A `Containerfile` and
nginx site config are added by later deployment work.
