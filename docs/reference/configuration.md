# Configuration

Every role reads environment variables. `NAME_FILE` names a file that
holds the value of `NAME`. `secrets.sh` creates what this page marks
(created).

## serve

| Variable | Meaning |
|---|---|
| `SERVER_PORT` | public HTTPS port (default `8443`) |
| `INTERNAL_PORT` | mutual-TLS port for health, readiness, `/metrics` and `/slo` (default `9090`) |
| `INTERNAL_HOST` | listen address of the internal port (default `127.0.0.1`; Compose `0.0.0.0`) |
| `TRACING_ENDPOINT` | OpenTelemetry collector, `host:port` of OTLP/gRPC with mutual TLS; empty sends no traces |
| `TRACING_SAMPLE_RATE` | share of requests traced, above 0, at most `0.1` (default `0.05`) |
| `TLS_CA_CERT`, `TLS_CERT`, `TLS_KEY` | the internal CA and the workload certificate |
| `DATABASE_URL` | libpq string with `sslmode=verify-full` and `sslrootcert`, user `aiyori_app`, no password, no `sslcert`/`sslkey` |
| `DATABASE_TLS_CERT`, `DATABASE_TLS_KEY` | on a shared PostgreSQL cluster (ADR 0034): the login's client certificate, both or neither (default the workload certificate) |
| `MONITOR_CA_CERT` | on a shared platform (ADR 0034): CA of the platform's Prometheus, admitted on the internal port (default none) |
| `DATABASE_MAX_CONNS` | PostgreSQL connections per api replica, at most 500 (default `30`) |
| `API_MAX_IN_FLIGHT` | requests one api replica works on at once, at most 10000 (default `512`); uploads, downloads, streams and the WebSocket take no slot |
| `REDIS_ADDR` | `host:port` of Redis |
| `REDIS_USERNAME`, `REDIS_PASSWORD` | the api's Redis ACL user, also Centrifuge's |
| `REALTIME_SIGNING_KEY` | PKCS #8 PEM P-256 key that signs realtime tokens (created) |
| `STORAGE` | attachments on `disk` (default) or `s3` |
| `STORAGE_DIR` | directory for `disk` (default `/var/lib/aiyori/attachments`) |
| `STORAGE_S3_REGION`, `STORAGE_S3_BUCKET` | the bucket for `s3` |
| `STORAGE_S3_ACCESS_KEY_ID`, `STORAGE_S3_SECRET_ACCESS_KEY` | its credentials; `STORAGE_S3_USE_DEFAULT_CREDENTIALS=true` takes the AWS SDK's chain |
| `STORAGE_S3_ENDPOINT`, `STORAGE_S3_FORCE_PATH_STYLE`, `STORAGE_S3_ALLOW_INSECURE_ENDPOINT` | an S3 service other than AWS: URL, path-style addressing, `http` (never in production) |
| `STORAGE_S3_SSE`, `STORAGE_S3_SSE_KMS_KEY_ID` | server-side encryption (default `AES256`; `aws:kms` with a key id) |
| `STORAGE_SPOOL_DIR` | for `s3`, where uploads of unknown length wait; needs room for `IMPORT_MAX_ARCHIVE_MB` (default the system's temporary directory) |
| `STORAGE_ENCRYPTION_KEY` | 64 hex digits, AES-256 key of the attachments (created); each backup carries it, encrypted |
| `AUDIT_CHAIN_KEY` | 64 hex digits, seals the audit log's HMAC chain (created); each backup carries it, encrypted |
| `AUDIT_CHAIN_KEYS_OLDER` | earlier chain keys, newest first, one per line; empty or `none` until the first rotation |
| `AUDIT_CURSOR_KEY` | 64 hex digits, signs audit page cursors (created) |
| `AUDIT_TARGET_KEY` | 64 hex digits, names a workspace path a model chose in audit entries by a keyed hash (created); the work role holds it too |
| `AUDIT_RETENTION_DAYS` | days audit entries are kept (default `365`, at least `90`) |
| `AUDIT_HANDOVER_GRACE` | how long after an assistant run could act the api still takes the work role's entries of it as the run's (default `30m`, at least `15m`, the audit relay's retries) |
| `AUDIT_RETENTION_KEY` | 64 hex digits, keys the record of what audit retention removed (created) |
| `AUDIT_CUT_SIGNING_KEY` | PEM Ed25519 private key `audit-cut` signs with (created) |
| `AUDIT_CUT_VERIFYING_KEY` | PEM Ed25519 public key `audit-prune` verifies with |
| `INTEGRATION_KEY` | 64 hex digits, derives the signing secrets of webhooks and slash commands (created); a new key changes every secret |
| `SECRETS_KEK` | 64 hex digits, wraps sign-on providers' client secrets and built-in connectors' and meeting feeds' tokens ([Single sign-on](../explanation/sign-on.md); created); back it up |
| `AI_KEYS_PUBLIC_KEY` | PEM X25519 public key the api seals AI provider keys and remote connectors' tokens with ([How assistants are built](../explanation/assistants.md#who-pays), [Connectors](../explanation/connectors.md); created) |
| `SECRETS_KEKS_OLDER` | earlier keys, newest first, one per line, until `aiyori rekey` re-wrapped; empty or `none` until the first rotation |
| `SCHEDULED_MESSAGES_INTERVAL` | how often due scheduled messages are sent (default `15s`) |
| `REMINDERS_INTERVAL` | how often due reminders are checked (default `15s`) |
| `ASSISTANT_TASKS_INTERVAL` | how often assistants' due tasks and follow-ups run (default `15s`) |
| `RETENTION_INTERVAL` | how often the retention sweep runs (default `1h`) |
| `DRAFT_MAX_AGE` | how long a draft is kept after it was last saved (default `2160h`, 90 days) |
| `ASSISTANT_RUN_RETENTION` | how long a run keeps who asked for it (default `87672h`) |
| `AGENT_INVOCATION_RETENTION` | how long an agent invocation keeps who asked for it, outside conversations under a legal hold (default: `ASSISTANT_RUN_RETENTION`) |
| `AGENT_INVOCATIONS_PER_ASKER_PER_HOUR` | agent invocations one person asks for per hour, every runtime; deliveries to a member and an integration's firings do not count (default `30`) |
| `AGENT_INVOCATIONS_PER_CHANNEL_PER_HOUR` | agent invocations per conversation per hour, counted as above (default `60`) |
| `SAML_METADATA_INTERVAL` | how often SAML metadata URLs are fetched (default `24h`) |
| `NOTIFY_AVAILABILITY_INTERVAL` | how often automatic do-not-disturb changes are announced (default `1m`) |
| `VAPID_PRIVATE_KEY` | PKCS #8 PEM P-256 key that signs web push (created); empty turns web push off |
| `VAPID_SUBJECT` | contact for push services, `mailto:` or https (default `PUBLIC_URL`) |
| `SMTP_HOST` | mail server for the digest and account mail; empty (default) sends no mail |
| `SMTP_PORT`, `SMTP_TLS` | its port (default `465`) and `implicit` (default) or `starttls` |
| `SMTP_USERNAME`, `SMTP_PASSWORD` | its login; none when the username is empty |
| `SMTP_FROM` | sender address; required with `SMTP_HOST`. Without a name in it the workspace's name is the sender's; a name given here (`Aiyori <noreply@example.com>`) wins |
| `SMTP_DIAL_TIMEOUT` | how long a connection to the mail server may take (default `5s`); a mail as a whole has 30 s |
| `MAIL_RECIPIENT_ALLOWLIST` | comma-separated addresses that alone may get mail (default every confirmed address) |
| `DELIVERY_DIGEST_INTERVAL` | how often due digests are sent (default `1m`) |
| `DICTATION_TIMEOUT` | wait for the speech-to-text service (default `1m`, at most `90s`) |
| `SCANNING_TIMEOUT` | wait for the malware scanner for one file (default `1m`, at most `2m`) |
| `TRANSFER_IDLE_TIMEOUT` | how long a transfer may stall (default `30s`) |
| `UPLOAD_MIN_RATE` | slowest upload in bytes per second (default `65536`) |
| `UPLOAD_QUOTA_ACCOUNT_GB` | what one account's files take at most, in GiB; `0` for no limit (default `10`) |
| `UPLOAD_QUOTA_WORKSPACE_GB` | what all files take at most, in GiB; `0` for no limit (default `1024`) |
| `EMOJI_MAX`, `EMOJI_MAX_PER_PERSON` | most custom emoji of the workspace (default `2000`) and that one person adds (default `200`) |
| `DOWNLOAD_MIN_RATE` | slowest download in bytes per second (default `65536`) |
| `SEARCH_TIMEOUT` | longest message search, and the longest wait for the documents and record entries beside it (default `5s`) |
| `SEARCH_MAX_CONCURRENT` | message searches at once (default `4`) |
| `IMPORT_MAX_ARCHIVE_MB` | largest Mattermost export uploaded over HTTP, in MiB (default `2048`, at most `8192`); web reads it too |
| `IMPORT_MAX_ENTRIES`, `IMPORT_MAX_LINES` | most files in an export (default `100000`) and JSONL lines (default `5000000`) |
| `IMPORT_ARCHIVE_DAYS` | days an unfinished import's archive is kept (default `7`) |
| `WORKFLOWS_MAX_PER_CHANNEL`, `WORKFLOWS_MAX_RUNS_PER_HOUR`, `WORKFLOWS_MAX_RUNS_AT_ONCE` | ceilings of the workflows policy's workflows per channel (default `200`), runs of one workflow per hour (default `1000`) and at once (default `50`); a policy value above one counts as the ceiling |
| `WORKFLOWS_MAX_FAILURES_BEFORE_PAUSE`, `WORKFLOWS_MAX_RUN_DEPTH` | ceilings of the failed runs in a row before a workflow pauses (default `20`) and of how deep what runs cause may go (default `5`) |
| `WORKFLOWS_MAX_STEPS`, `WORKFLOWS_MAX_BRANCHES` | ceilings of the steps a workflow definition holds, nested ones included (default `500`, at most `1000`), and of the branches of a parallel step (default `20`, `2` to `20`) |
| `WORKFLOWS_MIN_INTERVAL_MINUTES` | floor of the policy's shortest interval of a schedule, in minutes (default `1`, at most `1440`); a policy value below it counts as the floor |
| `WORKFLOWS_MAX_DATA_PER_RUN` | ceiling of a workflow run's data in bytes, the names and values its trigger and steps gave (default `8388608`, 8 MiB; `1024` to `1073741824`); a run that would pass the policy's value fails as `dataLimit` |
| `DOCUMENTS_MAX_PER_CONVERSATION`, `DOCUMENTS_MAX_BLOCKS` | ceilings of the documents policy's documents per conversation (default `1000`) and blocks per document (default `10000`); a policy value above one counts as the ceiling |
| `DOCUMENTS_MAX_STATE_BYTES`, `DOCUMENTS_MAX_COMMIT_BYTES` | ceilings of a document's size in bytes (default `8388608`, 8 MiB; `1024` to `16777216`) and of one change sent to it (default `1048576`, 1 MiB; `1024` to `1048576`) |
| `DATASETS_MAX_PER_CHANNEL`, `DATASETS_MAX_ROWS`, `DATASETS_MAX_WRITES_PER_MINUTE` | ceilings of the data sets policy's data sets per channel (default `500`), rows of one data set (default `100000`) and writes into one a minute (default `600`); a policy value above one counts as the ceiling |
| `ALLOWED_PEERS` | comma-separated SPIFFE IDs that may call the public port |
| `TRUSTED_PROXIES` | comma-separated networks whose `X-Forwarded-For` is believed |
| `PUBLIC_URL` | https origin people open (`https://chat.example.org`) |
| `AI_PROVIDER` | rho-llm provider of `AI_ORGANIZATION_KEY` (default `anthropic`); `fake` is a keyless test model, `scripted` needs `DEMO_MODE=true` |
| `AI_COMMAND_ANSWER_TTL` | how long a personal slash command's answer stays in Redis (default `10m`) |
| `AI_EVALUATIONS_PER_PERSON_PER_HOUR` | assistant evaluations one person starts per hour (default `3`) |
| `AI_SEARCH_WAIT` | how long `searchWorkspace` waits for its question's embedding (default `10s`) |
| `AI_WORKSPACE_MAX_MB` | most MB of an assistant workspace ([Agent tools and sandbox](../explanation/agent-tools.md#the-workspace); default `25`, at most `200`) |
| `AI_WORKSPACE_TTL` | how long an unused workspace stays (default `168h`) |
| `LOG_LEVEL` | `debug`, `info` (default), `warn`, `error` |
| `SWITCHED_OFF` | comma-separated kill switches held off whatever admins set: modules (`integrations`) or parts (`assistant.runs`); set it on api and work alike; it is one process's and pauses no queue, see OPERATIONS.md, Kill switches |
| `SWITCHES_REREAD` | how often the kill switches are read again without a change telling (default `5m`) |

serve also reads `AI_RUNS_PER_PERSON_PER_HOUR`, `AI_CONTEXT_TOKENS` and
`AI_CONTEXT_MESSAGES` (work).

## work

Runs the background jobs. Reads like serve `INTERNAL_PORT`,
`INTERNAL_HOST`, `TRACING_*`, `TLS_*`, `DATABASE_URL`, `DATABASE_TLS_*`,
`MONITOR_CA_CERT`, `REDIS_ADDR`, `PUBLIC_URL`, the `STORAGE` variables
except `STORAGE_ENCRYPTION_KEY`, `AUDIT_TARGET_KEY`, `AI_PROVIDER`, `AI_COMMAND_ANSWER_TTL`,
`AI_SEARCH_WAIT`, `AI_WORKSPACE_MAX_MB`, `AGENT_INVOCATIONS_PER_ASKER_PER_HOUR`,
`AGENT_INVOCATIONS_PER_CHANNEL_PER_HOUR` (a wake of an agent that is no member
counts in the same Redis keys as a message), `SWITCHED_OFF`, `SWITCHES_REREAD` and `LOG_LEVEL`, and:

| Variable | Meaning |
|---|---|
| `REDIS_USERNAME`, `REDIS_PASSWORD` | the work role's Redis ACL user |
| `AI_KEYS_PRIVATE_KEY` | PEM X25519 private key that opens AI provider keys and remote connectors' tokens ([How assistants are built](../explanation/assistants.md#who-pays); created); back it up |
| `AI_KEYS_PRIVATE_KEYS_OLDER` | earlier private keys, newest first, PEM blocks one after another, until `aiyori rekey` re-wrapped; empty or `none` until the first rotation |
| `AI_KEYS_KEK`, `AI_KEYS_KEKS_OLDER` | the symmetric key the pair replaced and its earlier keys: they only open, until `aiyori rekey` moved what they sealed; empty or `none` once it did |
| `AI_ORGANIZATION_KEY` | fallback key for test hosts while admins stored none ([How assistants are built](../explanation/assistants.md#who-pays)) |
| `UPLOAD_MAX_AGE` | how long an upload may wait for a message (default `24h`) |
| `UPLOAD_PURGE_INTERVAL` | how often the purge runs (default `10m`) |
| `AI_MAX_RUNS` | model calls at once per work process (default `4`) |
| `AI_MAX_RUNS_PER_PERSON` | model calls of one person or observed channel at once (default `2`) |
| `AI_RUNS_PER_PERSON_PER_HOUR` | runs one person starts per hour (default `30`) |
| `AI_SEARCHES_PER_PERSON_PER_HOUR` | `searchWorkspace` embeddings per person per hour (default `120`) |
| `AI_EMBED_BATCH` | messages embedded per pass (default `500`) |
| `AI_OBSERVE_DECISIONS_PER_CHANNEL_PER_HOUR` | an observer's small-model decisions per channel per hour (default `1000`) |
| `AI_OBSERVE_ANSWERS_PER_CHANNEL_PER_HOUR` | an observer's answers per channel per hour (default `60`) |
| `AI_EVENT_RULE_RUNS_PER_CHANNEL_PER_HOUR` | event-rule runs per channel per hour (default `30`) |
| `AI_STALE_ANSWER_AFTER` | age after which an answer without a live job fails (default `18m`; three attempts of twice `AI_RUN_TIMEOUT` and two minutes each) |
| `AI_RUN_TIMEOUT` | longest model call (default `2m`) |
| `AI_MAX_TOOL_CALLS` | tool calls per answer (default `8`) |
| `AI_CONFIRMATION_TTL` | wait for a person's confirmation (default `24h`) |
| `AI_MAX_OUTPUT_TOKENS` | tokens per answer (default `1024`) |
| `AI_CONTEXT_TOKENS`, `AI_CONTEXT_MESSAGES` | conversation tokens sent to the model (default `64000`) and messages a run reads (default `1000`) |
| `AI_STREAM_FLUSH` | how often a streaming answer is stored (default `700ms`) |
| `AI_FAKE_DELAY` | pause between words with `fake` or `scripted` (default none) |
| `SANDBOX_URL`, `SANDBOX_INTERNET_URL` | comma-separated OpenSandbox servers for offline and internet skills ([Agent tools and sandbox](../explanation/agent-tools.md)); empty (default) offers none |
| `SANDBOX_API_KEY_<n>`, `SANDBOX_INTERNET_API_KEY_<n>` | API key of the n-th server of `SANDBOX_URL` and `SANDBOX_INTERNET_URL`, from 1, each its own (created as files) |
| `SANDBOX_INTERNET_PROXY` | required with `SANDBOX_INTERNET_URL`: one `sandbox-proxy` per server, in order |
| `SANDBOX_PROXY_SECRET` | shared with `sandbox-proxy`, signs a run's proxy credential (created as a file) |
| `SANDBOX_IMAGE` | image of scripts and commands, pinned by digest (default a Python slim image) |
| `BROWSER_IMAGE` | Playwright MCP image of a browser, pinned by digest (default `mcr.microsoft.com/playwright/mcp:v0.0.86`) |
| `BROWSER_CPU_MILLIS`, `BROWSER_MEMORY_MIB`, `BROWSER_TIMEOUT` | one browser run (default `1000`, `1536`, `2m`) |
| `SANDBOX_COMMAND_CPU_MILLIS`, `SANDBOX_COMMAND_MEMORY_MIB`, `SANDBOX_COMMAND_TIMEOUT` | one assistant command ([Agent tools and sandbox](../explanation/agent-tools.md#the-workspace); default `1000`, `1024`, `5m`) |
| `AI_WEB_SEARCH_URL` | SearXNG server for `web_search` where the provider has none; empty (default): only Anthropic models search |
| `SANDBOX_INPUTS_URL` | the api over mutual TLS for sandboxes' inputs and tools (Compose `https://api:8443`) |
| `SANDBOX_CPU_MILLIS`, `SANDBOX_MEMORY_MIB` | all sandboxes together (default `2000`, `4096`) |
| `SANDBOX_RUNS_PER_PERSON`, `SANDBOX_RUNS_PER_CHANNEL`, `SANDBOX_RUNS_PER_SKILL` | scripts at once per person, channel or skill (default `2` each) |
| `SANDBOX_MAX_WAIT` | how long an answer waits for its script (default `1h`) |

## sandbox-proxy

The only way out of internet skills' sandboxes ([Agent tools and sandbox](../explanation/agent-tools.md)).

| Variable | Meaning |
|---|---|
| `SANDBOX_PROXY_ADDR` | listen address (default `:3128`) |
| `PUBLIC_URL` | Aiyori's address, reached only with a credential `SANDBOX_PROXY_SECRET` verifies |
| `SANDBOX_PROXY_SECRET` | secret the work role signs run credentials with |

## docker-proxy

The only holder of the Docker socket, for OpenSandbox ([Agent tools and sandbox](../explanation/agent-tools.md)).

| Variable | Meaning |
|---|---|
| `DOCKER_PROXY_ADDR` | listen address (default `:2375`) |
| `DOCKER_PROXY_SOCKET` | the Docker socket (default `/var/run/docker.sock`) |
| `DOCKER_PROXY_CLIENTS` | required: `address=network` per server, comma-separated |
| `DOCKER_PROXY_IMAGES` | required: pinned images a sandbox may run, comma-separated |
| `DOCKER_PROXY_RUNTIME` | runtime every container must name (default `runsc`) |
| `DOCKER_PROXY_MAX_MEMORY_MIB`, `DOCKER_PROXY_MAX_CPU_MILLIS`, `DOCKER_PROXY_MAX_PIDS` | limits per container (default `8192`, `4000`, `256`) |
| `DOCKER_PROXY_MAX_STORAGE_MIB` | a container's writable layer (Docker `StorageOpt` size, needs overlay2 on xfs with `pquota`); unset: no bound |

## migrate

| Variable | Meaning |
|---|---|
| `DATABASE_URL` | libpq string with `sslmode=verify-full`, `sslrootcert`, `sslcert`, `sslkey`, user `aiyori_migrate`, no password |

## certs

| Flag | Meaning |
|---|---|
| `-plan` | the certificate plan (default `/etc/aiyori/certs.json`) |
| `-ca-dir` | the CA directory, created when empty (default `/ca`) |
| `-out` | one subdirectory per workload (default `/certs`) |
| `-every` | renewal check interval; `0` issues once and exits |

## provision

Prepares an instance's database on a shared PostgreSQL cluster
(ADR 0034) and exits. Reads `ADMIN_DATABASE_URL`: the maintenance
database as an administrator with `CREATEDB` and `CREATEROLE`.

| Flag | Meaning |
|---|---|
| `-instance` | the instance's name, prefix of its database, role and logins |
| `-reset` | with `-instance`: drop the instance's database and provision it empty for a restore |
| `-platform` | once per cluster as superuser: the `aiyori_*` groups, `aiyori_monitor` and the template `aiyori_template` |
| `-admin` | with `-platform`: the administrator's role |

## invite

Prints a one-time invitation link and exits. Reads `DATABASE_URL`,
`PUBLIC_URL`, `TLS_*` and the `AUDIT_` variables.

| Flag | Meaning |
|---|---|
| `-email` | the person's address |
| `-role` | `admin` or `member` (default `member`) |
| `-once` | with `-role admin`: only while no admin is enabled (ADR 0034) |
| `-mail` | mail the link instead of printing it; needs `SMTP_HOST` |

## audit-verify

Verifies the audit log's chain, prints its head and exits non-zero when
it does not verify. Reads `DATABASE_URL`, `TLS_*` and the `AUDIT_`
variables.

| Flag | Meaning |
|---|---|
| `-anchor` | a head an earlier run printed; the chain must still contain it |

## rekey

Re-wraps every sealed value under the current `SECRETS_KEK` and AI
keys' pair; runs at every start between migrate and serve, and refuses
a public key that is not the private key's. Reads `DATABASE_URL`,
`TLS_*`, `SECRETS_KEK`, `SECRETS_KEKS_OLDER`, `AI_KEYS_PUBLIC_KEY` and
the AI keys' variables of work.

## Demo mode

Set on serve and work of a demo instance (OPERATIONS, Demo mode).

| Variable | Meaning |
|---|---|
| `DEMO_MODE` | `true` offers visitor accounts erased when their session ends, needs `STORAGE=disk` and turns off the audit log (default `false`). The api refuses to start on a database whose accounts do not match the setting |
| `DEMO_LANGUAGE` | `en` (default), `de` or `es` |
| `DEMO_AI_LIMIT` | work: `AI_ORGANIZATION_KEY`'s US dollar limit per `DEMO_RESET_INTERVAL` (default 1) |
| `DEMO_MAX_VISITORS` | serve: visitors at once (default 50) |
| `DEMO_VISITS_PER_ADDRESS` | serve: visits per client address per hour (default 5) |
| `DEMO_VISIT_LENGTH` | serve: a visit's session lifetime and idle timeout (default `1h`) |
| `DEMO_SWEEP_INTERVAL` | serve: how often ended visits are erased (default `1m`) |

## demo

Resets a demo instance to its seed and exits. Reads `DEMO_MODE`,
`DEMO_LANGUAGE`, and:

| Variable | Meaning |
|---|---|
| `DATABASE_URL` | the database as `aiyori_migrate` |
| `STORAGE_DIR` | the attachments' directory |
| `PUBLIC_URL` | the origin the seed calls |
| `DEMO_API_ADDR` | address to connect to instead of the public host (Compose `web:8443`) |
| `DEMO_API_CA_FILE` | PEM of an additional CA to trust |

| Flag | Meaning |
|---|---|
| `-every` | reset this often; `0` (default) resets once |

## health

Reads `TLS_*` and `INTERNAL_PORT`; exits 0 when the local service is
ready.

## web (Caddy)

| Variable | Meaning |
|---|---|
| `PUBLIC_HOST` | public host name (default `localhost`) |
| `PUBLIC_TLS` | `internal` (default), a certificate's and key's paths, or an e-mail address for ACME |
| `SECURITY_CONTACT` | `Contact` of `/.well-known/security.txt`; unset (default), no such file |
| `HTTP_VERSIONS` | versions served (default `h1 h2 h3`) |
| `PROXY_PROTOCOL_FROM` | networks whose PROXY protocol header is believed (default none) |

## Compose host

`deploy/compose/.env` beyond the roles' variables (OPERATIONS, Layout).

| Variable | Meaning |
|---|---|
| `POSTGRES_MEMORY`, `API_MEMORY`, `WORK_MEMORY`, `WEB_MEMORY` | memory limits (default `768m`, `1g`, `1g`, `1536m`) |
| `API_GOMEMLIMIT`, `WORK_GOMEMLIMIT`, `WEB_GOMEMLIMIT` | Go heap soft limits, 85% of the memory limits (default `870MiB`, `870MiB`, `1305MiB`) |
| `POSTGRES_CPUS`, `API_CPUS`, `WORK_CPUS`, `WEB_CPUS` | CPU limits (default 4, 4, 2, 2); `deploy.sh start` refuses one above the host's CPUs |
| `BACKUP_RECIPIENTS` | age recipients file `backup.sh` encrypts to (default `.state/backup-recipients.txt`), an absolute path; the environment wins over `.env`; without one it refuses |
| `BACKUP_UNENCRYPTED` | `yes`: `backup.sh` writes plaintext and leaves the secrets out, warning on every run; unsafe once a copy leaves the host; the environment wins over `.env` |
| `BACKUP_IDENTITY` | age identity file that decrypts a backup: restore, `restore-test.sh`, and a release that stops the one before; keep it off the host otherwise |
| `BACKUP_MAX_AGE_HOURS` | hours after the last complete `backup.sh` backup until `BackupTooOld` fires (default 26), or after the schedule came while none was recorded |
| `BACKUP_TIME` | daily time of the scheduled backup, `HH:MM` (default `03:15`); then `deploy.sh schedule` |
| `BACKUP_ROOT` | directory of its own for the backups, scheduled and before a release (default `/var/backups/aiyori`); a system or home directory is refused |
| `BACKUP_KEEP_DAYS` | days the scheduled backup keeps backups in `BACKUP_ROOT` (default 14) |
| `BACKUP_COPY_TO` | rsync destination each scheduled backup copies `BACKUP_ROOT` to, such as `backup-host:aiyori/` (default none) |
| `WAL_ARCHIVE_TO` | rsync destination of the WAL archive; set, it schedules the WAL runs and the weekly base backup (default none) |
| `TRAEFIK_NETWORK` | behind Traefik, required: the Docker network web joins |
| `TRAEFIK_ADDRESS` | behind Traefik, required: Traefik's single IPv4 address |
| `TRAEFIK_ENTRYPOINT` | behind Traefik: the entrypoint on port 443 (default `websecure`) |
| `TRAEFIK_ROUTER` | behind Traefik: name of web's router and service (default `aiyori`) |
| `FIRST_ADMIN_EMAIL` | the first admin, invited once by `deploy.sh install` |
