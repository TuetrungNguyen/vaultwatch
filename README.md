# VaultWatch

**A secrets manager that assumes its credentials will leak, and catches it when they do.**

VaultWatch stores secrets and issues short-lived database credentials, like a small HashiCorp Vault.
It also watches how every credential is used. When a credential shows up somewhere it shouldn't,
for example a password issued to one host being used from another, it detects the misuse in
real time and contains it automatically by revoking the lease and killing the attacker's session.

```
 service ──login──► vw-server ──CREATE ROLE──► Postgres ◄──stolen password── attacker
                       │                          │
                 audit chain                connection logs
                       └────────► NATS ◄──────────┘
                                   │
                              detector ── "issued to host A, used from host B" (VW-002)
                                   │
                              responder ──revoke lease──► vw-server ──DROP ROLE, kill session──► Postgres
```

| System design | Security |
|---|---|
| Raft consensus, CP secrets plane / AP detection plane | AES-256-GCM envelope encryption, Shamir unseal |
| Event streaming with NATS JetStream, idempotent consumers | Tamper-evident audit log (hash chain + signed checkpoints) |
| Group-commit write-ahead log | Detection rules mapped to MITRE ATT&CK, honeytokens |
| gRPC between services, mTLS everywhere | Automated containment, threat model, self-pentest |

## Status

**Phase 0 (scaffolding) complete.** Next: Phase 1, a thin end-to-end slice that makes the
stolen-credential demo work. The full design, roadmap, and progress live in [AGENTS.md](AGENTS.md).

## Quickstart

Requires Go 1.27+, Docker, and `make`.

```bash
make certs   # generate a dev CA + mTLS certs into ./.certs (gitignored)
make up      # start vw-server, NATS, Postgres; creates .env with a random DB password
make build   # build ./bin/vw, ./bin/vw-server, ./bin/vw-devca
./bin/vw status
```

```
server:  http://127.0.0.1:8200
status:  ok
```

Stop with `make down`. All ports bind to `127.0.0.1` only.

## Developer commands

| Command | What it does |
|---|---|
| `make build` | Build all binaries into `./bin` |
| `make test` | Unit tests with the race detector |
| `make lint` | `go vet` + `golangci-lint` |
| `make sec` | `gosec` static security scan |
| `make vuln` | `govulncheck` dependency vulnerability scan |
| `make check` | Everything CI runs |
| `make certs` | Dev CA + component certificates |
| `make up` / `make down` / `make logs` / `make ps` | Local Docker stack |

## Repository layout

```
cmd/            vw (CLI), vw-server, vw-devca, and later the pipeline services
internal/       server, devca, version; later storage, crypto, audit, engines, detect, ...
deploy/         Dockerfiles and docker-compose
.github/        CI: lint, race tests, gosec, govulncheck, image build + smoke test
AGENTS.md       design, roadmap, status, and decision log
```

## Security notes

- Never commit real secrets. `.env` and `.certs/` are gitignored and generated locally.
- The dev CA is for local development only.
- The server container runs as non-root with a read-only filesystem and all capabilities dropped.
