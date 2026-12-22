# AGENTS.md — VaultWatch

> **Single source of truth for this project.** Any AI agent (or human) working in this repo
> must read this file first, keep it accurate, and update it before ending a work session.
> If the code and this file disagree, fix whichever is wrong and note it in the Changelog.

---

## 0. Agent Protocol (read before doing anything)

### 0.1 Start of every session
1. Read this whole file. Start with §1 (Status Snapshot), then go to §9 (Roadmap).
2. Run `git log --oneline -15` and `git status` to check that the snapshot matches reality.
3. Pick the **first unchecked task in the current phase** unless the user tells you otherwise.
   Do not skip ahead to a later phase unless every task it depends on is done.
4. Before you write code, read the spec section for that component (§5–§7).

### 0.2 While working
- Keep changes scoped to one task ID (for example `P1.3`) where possible. Put the task ID in the commit message:
  `P1.3: add AES-GCM envelope encryption for KV engine`.
- If you find something that is wrong, missing, or should be done differently, **do not silently
  diverge from the plan.** Either follow the plan, or update the plan first and add a Decision Log entry (§12).
- If a task turns out to be too big, split it into sub-tasks (`P1.3a`, `P1.3b`) in §9.

### 0.3 Before ending a session (required)
1. Check off completed tasks in §9: `- [x] P1.3 ... (done YYYY-MM-DD, commit abc1234)`.
2. Mark in-progress work `- [~]` and add a one-line note on where you stopped.
3. Update §1 (Status Snapshot): current phase, last completed task, next task, blockers.
4. Update §10 (Implementation Notes) with *what actually exists*: files, how it works, and any
   deviations from the spec.
5. Add one line to the Changelog (§14).
6. Make sure the build and tests pass (`make test`), or record in §1 that they fail and why.

### 0.4 Checkbox legend
| Mark | Meaning |
|---|---|
| `- [ ]` | Not started |
| `- [~]` | In progress / partially done (add a note) |
| `- [x]` | Done (add date + commit) |
| `- [-]` | Dropped / superseded (add reason + Decision Log reference) |

### 0.5 Hard rules
- **Never commit real secrets**, tokens, private keys, or `.env` files. Test keys are generated at runtime or kept under `testdata/`, clearly fake.
- **Never log secret values.** Audit events contain metadata only (see §5.6).
- Do not delete history from this file. Strike items out, mark them `[-]`, or move them; never erase them.
- Do not weaken a security property (encryption, authn, audit integrity) to make a test pass.
- Keep the project runnable with **one command** (`make up`) at every phase boundary.

---

## 1. Status Snapshot

> Update this section at the end of every session.

| Field | Value |
|---|---|
| **Current phase** | Phase 0 complete → starting Phase 1 — Vertical slice |
| **Last completed task** | P0.5 |
| **Next task** | P1.1 (storage interface + memory/Pebble backends) |
| **Build status** | `make test`, `golangci-lint`, `gosec` pass locally; CI green on `phase-0` (run 51149371138) |
| **Blockers** | None |
| **Last updated** | 2026-12-22 |

---

## 2. Project Summary

**VaultWatch** is a secrets manager with a built-in detection and response pipeline.

It **stores secrets**, **issues short-lived credentials**, **watches how those credentials are
used**, **detects misuse** in real time, and **contains it automatically** by revoking leases,
rotating secrets, and locking identities. A web dashboard shows the whole loop as it happens.

**Core thesis:** *Assume credentials will leak. Design a system that notices within seconds and
contains the damage automatically.*

### 2.1 What this project demonstrates
| System design | Cybersecurity |
|---|---|
| Raft consensus / CP data store | Envelope encryption, key hierarchy, Shamir unseal |
| Event streaming, partitioning, backpressure | Detection engineering, MITRE ATT&CK mapping |
| Idempotent consumers, at-least-once delivery | Honeytokens / deception |
| Failure-mode analysis (fail-open vs. fail-closed) | Tamper-evident audit logs (hash chain + signatures) |
| Load testing with published latency percentiles | Threat modeling (STRIDE), self-pentest |
| Service boundaries, gRPC, mTLS | Zero-trust service auth, short-lived credentials |

### 2.2 Headline demo (the target end state)
1. A demo service gets a dynamic Postgres credential from VaultWatch.
2. An "attacker" container steals that credential and uses it from a different host.
3. VaultWatch correlates *issued to host A* with *used from host B* and fires a `credential-lineage-mismatch` alert.
4. A playbook revokes the lease, and Postgres drops the attacker's session.
5. The dashboard shows the alert, the lineage graph, and the measured **time-to-contain** (target: p95 < 3s).

### 2.3 Non-goals
- Production-grade replacement for HashiCorp Vault.
- Multi-region replication.
- Full SIEM (we only ingest telemetry relevant to secret usage).
- Supporting every cloud provider. AWS-style credentials are mocked or added as a stretch goal.

---

## 3. Architecture

```
            ┌──────────── Clients (services, CLI, CI jobs, Dashboard BFF) ───────────┐
            │        mTLS + short-lived auth tokens (AppRole / OIDC / static)         │
            └──────────────────────────────────┬──────────────────────────────────────┘
                                               ▼
   ┌────────────────────── SECRETS PLANE  (vw-server, 1 → 3/5 node Raft) ───────────────┐
   │  HTTP API ─► AuthN ─► Policy engine ─► Secret engines                              │
   │                                         • kv        (versioned, envelope-encrypted)│
   │                                         • database  (dynamic Postgres creds)       │
   │                                         • canary    (honeytokens)                  │
   │  Lease manager (TTL, renew, revoke)   Seal/unseal (Shamir)   Storage (Pebble/Raft) │
   │  Audit device: hash-chained, Ed25519-signed ──────────┐                            │
   └───────────────────────────────────────────────────────┼────────────────────────────┘
                                                           │  audit events
            Postgres connection logs ─► vw-shipper ────────┤
            Host/auth logs           ─► vw-shipper ────────┤
                                                           ▼
   ┌────────────────────── DETECTION PLANE ─────────────────────────────────────────────┐
   │  NATS JetStream  (subjects: audit.*, telemetry.*, alerts.*)                         │
   │     ├─► vw-normalizer  → common event schema + enrichment                          │
   │     ├─► vw-detector    → stateless rules + stateful sliding windows                │
   │     ├─► vw-correlator  → credential lineage (issued vs. used)                      │
   │     ├─► vw-chainverify → continuous audit hash-chain verification                  │
   │     └─► Event store: Postgres tables  (→ ClickHouse hot + MinIO cold in Phase 4)   │
   └──────────────────────────────────────┬──────────────────────────────────────────────┘
                                          ▼  alerts.*
   ┌────────────────────── RESPONSE PLANE ──────────────────────────────────────────────┐
   │  vw-responder: alert dedupe → playbook engine → gRPC calls back to vw-server        │
   │                (revoke lease, revoke-by-identity, rotate, lock role, notify)        │
   └──────────────────────────────────────┬──────────────────────────────────────────────┘
                                          ▼
   ┌────────────────────── PRESENTATION ────────────────────────────────────────────────┐
   │  Dashboard (Next.js) ◄─► BFF API (in Next.js server / Go) ◄─► vw-server, event store│
   │  Live updates via Server-Sent Events                                               │
   └────────────────────────────────────────────────────────────────────────────────────┘
```

### 3.1 Key design principles
1. **The secrets plane is CP and the detection plane is AP.** Secret reads must be consistent and
   may become unavailable during a partition. Detection can lag, but it must eventually see every event.
2. **The audit log must never be dropped silently, and it must never block reads indefinitely.** Each
   vw-server node writes audit events to a local durable buffer (WAL) first, using **group commit**
   (one writer goroutine, one fsync per batch; see §5.6), then ships them asynchronously.
   If the buffer fills, the node **fails closed** for writes and alerts. This is configurable and documented in the threat model.
3. **Detectors are idempotent.** Events carry a globally unique `event_id`. Consumers deduplicate.
4. **Partition the stream by identity**, so each identity's stateful windows live on one consumer.
5. **Everything is mTLS.** An internal CA (bootstrapped by `make certs`) issues certificates to each component.
6. **Least privilege for the responder.** It holds a scoped token that can only revoke, rotate, or lock. It cannot read secrets.

---

## 4. Tech Stack & Rationale

| Layer | Choice | Why |
|---|---|---|
| Backend language | **Go 1.23+** | Strong concurrency, mature crypto stdlib, author's primary backend language |
| Consensus | `hashicorp/raft` + `raft-boltdb` (or Pebble FSM) | Battle-tested, used by Vault/Consul |
| Storage engine | Pebble (single node) → Raft FSM over Pebble | Embedded, fast, no external DB for secrets |
| Public API | HTTP/JSON over mTLS (`net/http` + chi) | Easy for CLI/curl/demo clients |
| Internal RPC | **gRPC + Protocol Buffers** over mTLS | Typed contracts between responder ↔ server |
| Stream | **NATS JetStream** | Go-native, simple ops, durable consumers. Kafka noted as alternative (ADR-002) |
| Event store | **Postgres** (behind an `EventStore` interface) → **ClickHouse** in Phase 4 | Postgres is already running for dynamic creds; switch only when load tests show it's needed (D-009) |
| Cold storage | MinIO (S3-compatible), Phase 4 | Archive of raw events and audit segments |
| Dynamic creds target | PostgreSQL 16 | Realistic target, with connection logging for lineage |
| Frontend | **Next.js (App Router) + React + TypeScript + Tailwind + DaisyUI** | Author's frontend stack |
| Graph viz | React Flow | Credential lineage graph |
| Charts | Recharts | Alert/latency charts |
| Local orchestration | Docker Compose | One-command `make up` |
| Stretch orchestration | Kubernetes manifests + Helm | Phase 7 |
| Load testing | k6 | Publish p50/p95/p99 |
| CI | GitHub Actions | lint, test, `govulncheck`, `gosec`, `npm audit`, container scan (Trivy) |

---

## 5. Component Spec — Secrets Plane (`vw-server`)

### 5.1 Key hierarchy & encryption
```
Unseal key shares (Shamir, N=5, T=3)  ──combine──►  Unseal Key (UK, 256-bit)
UK  ──decrypts──►  Root Key (RK, 256-bit, stored encrypted in storage at /sys/root)
RK  ──decrypts──►  Data Encryption Keys (DEK, one per mount, rotatable, versioned keyring)
DEK ──AES-256-GCM──► secret payloads
```
- Cipher: **AES-256-GCM**, random 96-bit nonce per encryption, stored with ciphertext.
- **AAD = `mount_id || path || version`.** This prevents an attacker with storage access from swapping ciphertexts between paths.
- Keyring rotation: new DEK version for new writes. Old versions are kept for decryption. Background re-wrap job is optional.
- Keys are zeroed from memory on seal (best effort in Go; document the limitation).
- Dev mode (`-dev`): auto-unsealed with a single in-memory key. **Never enabled by default.**

### 5.2 Seal / unseal
- `vw operator init` → generates RK and UK, splits UK into shares, prints the shares once along with an initial root token.
- `vw operator unseal <share>` → accumulates shares in memory. At threshold T, decrypts RK and the server becomes active.
- While sealed, every endpoint except `/v1/sys/health`, `/v1/sys/seal-status`, and `/v1/sys/unseal` returns `503`.

### 5.3 Authentication
| Method | Use | Notes |
|---|---|---|
| `token` | Root/break-glass, internal | Tokens are random 32 bytes, stored as SHA-256 hash, TTL + max TTL |
| `approle` | Services | `role_id` + `secret_id` → short-lived token. `secret_id` can be single-use and CIDR-bound |
| `oidc` (stretch) | Humans via dashboard | P5.7 |

Tokens carry: `accessor`, `policies[]`, `ttl`, `expires_at`, `bound_cidrs[]`, `identity_id`, `parent`.
Revoking a parent revokes its children (token tree).

### 5.4 Policy engine
- Path-based ACL with globs, inspired by Vault HCL but written in YAML:
```yaml
name: orders-service
rules:
  - path: "kv/data/orders/*"
    capabilities: [read]
  - path: "database/creds/orders-ro"
    capabilities: [read]
```
- Capabilities: `create, read, update, delete, list, sudo, deny`. **Deny always wins.**
- Policy denials are audited (detection uses them for escalation-attempt rules).

### 5.5 Secret engines
**`kv`**: versioned key/value store. Endpoints: `GET/PUT/DELETE /v1/kv/data/<path>`, `LIST /v1/kv/metadata/<path>`. Supports soft delete, destroy, and `max_versions`.

**`database`**: dynamic Postgres credentials.
- Config: connection URL (admin creds stored encrypted), role templates (`CREATE ROLE "{{name}}" LOGIN PASSWORD '{{password}}' VALID UNTIL '{{expiry}}'; GRANT ...`).
- Generated username format: **`v-<role>-<8 hex>`**. This is the lineage join key (§6.4).
- Lease created on issue. On revoke the engine runs `REVOKE` + `DROP ROLE` **and terminates active sessions** (`pg_terminate_backend`).

**`canary`**: honeytokens.
- Mount paths that look valuable (`kv/data/prod/aws-root`, `database/creds/prod-admin`) with realistic fake content.
- Any read produces an audit event with `canary=true`. No legitimate policy should grant these paths except a deliberately over-broad "victim" policy used in demos.

### 5.6 Audit device
Every request produces exactly one audit entry (request and response folded together):
```json
{
  "seq": 18233,
  "event_id": "01JF...ULID",
  "ts": "2026-12-22T18:04:05.123Z",
  "node_id": "vw-1",
  "type": "secret.read",
  "identity": {"id": "ident_ab12", "accessor": "acc_9f..", "auth_method": "approle", "role": "orders"},
  "source": {"ip": "10.0.3.7", "host_hint": "orders-7d9f"},
  "request": {"op": "read", "path_hmac": "hmac-sha256:3c1a..", "path_plain": "kv/data/orders/db"},
  "result": {"status": 200, "policy_denied": false, "lease_id": "database/creds/orders-ro/abc", "cred_username": "v-orders-ro-8f3a21bc"},
  "flags": {"canary": false, "root_token": false},
  "prev_hash": "sha256:9a7e..",
  "hash": "sha256:41b0.."
}
```
- `hash = SHA-256(canonical_json(entry without hash))`, chained via `prev_hash`.
- **Signed checkpoints (D-011):** instead of signing every entry, the node signs the current chain head every N entries (default 256) or every 100 ms, whichever comes first:
  `{"type":"audit.checkpoint","node_id":"vw-1","seq":18240,"head_hash":"sha256:..","ts":"..","sig":"ed25519:.."}`.
  Checkpoints are written into the chain itself, so they are shipped and verified like any entry. This is the Certificate Transparency model: same tamper evidence, a fraction of the signing work. Each node has its own Ed25519 audit key; public keys are published at `/v1/sys/audit/keys`.
- **Secret values and tokens are never logged.** Sensitive fields are HMAC'd with a per-cluster audit HMAC key. `path_plain` can be disabled by config.
- **Write path with group commit (D-010):** request handlers send entries over a channel to a single writer goroutine. The writer assigns `seq` and `prev_hash`, appends a batch to the WAL, calls fsync **once per batch**, then releases every waiting handler. Each request still waits until its entry is durable before responding; only the fsync cost is shared. Batch closes at 128 entries or 2 ms. The shipper then publishes to `audit.<node_id>` on JetStream.

### 5.7 Lease manager
- Every dynamic secret and token has a lease: `lease_id, issued_at, ttl, max_ttl, renewable, identity_id`.
- An expiry heap processes expirations. Revocation is idempotent and retried with backoff.
- API: `PUT /v1/sys/leases/renew`, `PUT /v1/sys/leases/revoke`, `PUT /v1/sys/leases/revoke-prefix`, **`PUT /v1/sys/leases/revoke-identity`** (used by playbooks).

### 5.8 High availability (Phase 4)
- 3 or 5 nodes, `hashicorp/raft`. Writes go to the leader. Followers forward requests (or redirect).
- Lease expiry runs on the leader only. After a leadership change, the new leader rebuilds its heap from storage.
- Each node keeps its own audit chain (per-node chains avoid cross-node ordering problems).

---

## 6. Component Spec — Detection Plane

### 6.1 Stream layout (NATS JetStream)
| Stream | Subjects | Retention | Notes |
|---|---|---|---|
| `AUDIT` | `audit.>` | 7d, file | From vw-server shippers |
| `TELEMETRY` | `telemetry.pg.>`, `telemetry.host.>` | 3d | From vw-shipper |
| `EVENTS` | `events.>` | 3d | Normalized, keyed by `identity_id` |
| `ALERTS` | `alerts.>` | 30d | Detector/correlator output |

### 6.2 Normalized event schema (`events.*`)
`event_id, ts, source (audit|pg|host), category (auth|secret|policy|db_session|system), action, outcome, identity_id, cred_username, src_ip, host, path, lease_id, canary, raw_ref`

### 6.3 Rule format (Sigma-inspired YAML)
```yaml
id: VW-003
title: Secret enumeration burst
attack: [T1552]            # MITRE ATT&CK
severity: medium
type: threshold            # match | threshold | sequence | lineage
match:
  category: secret
  action: [read, list]
group_by: [identity_id]
window: 60s
threshold: { distinct: path, gt: 25 }
response: [notify, throttle_identity]
```

### 6.4 Detection catalog
| ID | Name | Type | ATT&CK | Default response |
|---|---|---|---|---|
| VW-001 | Honeytoken accessed | match | T1552 | `revoke_identity`, `lock_role`, `notify:critical` |
| VW-002 | Credential lineage mismatch (issued to host A, used from host B) | lineage | T1078 | `revoke_lease`, `rotate`, `notify:high` |
| VW-003 | Secret enumeration burst | threshold | T1552 | `throttle_identity`, `notify` |
| VW-004 | Policy-denial burst followed by success via another role | sequence | T1078.004 / TA0004 | `lock_role`, `notify:high` |
| VW-005 | AppRole/token auth brute force | threshold | T1110 | `block_source`, `notify` |
| VW-006 | Audit chain break / sequence gap | system | T1070 | `notify:critical`, `freeze_writes` |
| VW-007 | Root token used outside break-glass window | match | T1078.003 | `notify:high`, `expire_token` |
| VW-008 | Expired/revoked credential still attempting DB login | match | T1078 | `block_source`, `notify` |

**Lineage correlation (VW-002) algorithm:**
1. On `secret.read` of `database/creds/*` → record `{cred_username → issued_src_ip, host, identity, lease_id, issued_at}` in a TTL map (backed by NATS KV so it survives restarts).
2. On `db_session.connect` from Postgres logs (`log_connections=on`) → look up `cred_username`.
3. If `src_ip ∉ allowed set(issued_src_ip, configured sidecar/proxy IPs)` → alert with both events attached.

### 6.5 Storage
- `vw-normalizer` batch-inserts through an `EventStore` interface into tables `events`, `alerts`, and `audit_entries`.
- **Phases 1–3:** Postgres implementation (a separate `vw_events` database on the same Postgres instance, indexed on `ts`, `identity_id`, `cred_username`).
- **Phase 4:** ClickHouse implementation, adopted only if k6 load tests show Postgres is the bottleneck. Hourly segments archived to MinIO as compressed NDJSON, with each segment's first and last hash for later verification.

---

## 7. Component Spec — Response Plane & Frontend

### 7.1 `vw-responder`
- Consumes `alerts.>`, deduplicates on `(rule_id, group_key, window)`.
- Executes the playbook actions declared by the rule via **gRPC** to vw-server (`ResponseService`):
  `RevokeLease, RevokeIdentity, RotateSecret, LockRole, ExpireToken, BlockSource, FreezeWrites`.
- Every action is itself audited, carrying the `alert_id` that caused it.
- Records `alert_ts → action_completed_ts` as the **time-to-contain** metric.
- **Dry-run mode** per rule (`response_mode: enforce | dry_run`) so detections can be tuned before they act.

### 7.2 Frontend (Dashboard)
**Stack:** Next.js App Router + TypeScript + Tailwind + DaisyUI, React Flow, Recharts.
**Pattern:** **Backend-for-Frontend (BFF).** The browser never holds a VaultWatch token. The Next.js
server holds the session (httpOnly, Secure, SameSite=Strict cookie) and calls vw-server with a scoped dashboard token.

**Pages**
| Route | Purpose |
|---|---|
| `/login` | Token/AppRole login (OIDC in P5.7) |
| `/` Overview | Seal status, cluster health, active leases, open alerts, time-to-contain p95, events/sec |
| `/secrets` | Browse KV paths and versions. **Values masked by default.** "Reveal" is an explicit action that is audited |
| `/leases` | Active leases by identity. Manual revoke |
| `/policies` | View/edit policies (YAML editor with validation) |
| `/alerts` | Live alert feed (SSE), severity filters, alert detail with raw events, actions taken |
| `/alerts/[id]` | Investigation view: timeline + **credential lineage graph** (identity → token → lease → cred → DB sessions) |
| `/audit` | Searchable audit log. Chain verification status per node (green/red), with the break location |
| `/detections` | Rule catalog, enable/disable, enforce vs. dry-run, hit counts |
| `/demo` | **Attack simulator:** buttons that run scripted attacks (steal cred, read honeytoken, enumerate, brute force) against the local stack and show detection/response live |

**Frontend security requirements**
- Strict CSP (no inline scripts, nonce-based), `X-Frame-Options: DENY`, HSTS.
- CSRF protection on all mutating BFF routes (SameSite=Strict + double-submit token).
- Server-side authorization: the BFF re-checks policy capabilities. UI hiding is not security.
- Reveal-secret responses are `Cache-Control: no-store`. The value is cleared from React state on navigation.
- `/demo` is only enabled when `VW_DEMO_MODE=true`.

---

## 8. Threat Model (summary — full version in `docs/threat-model.md`, P5.1)

**Assets:** secret payloads, root/unseal keys, tokens, audit log integrity, detection availability.

**Trust boundaries:** client ↔ vw-server; vw-server ↔ storage; vw-server ↔ NATS; responder ↔ vw-server; browser ↔ BFF.

| STRIDE | Example threat | Mitigation |
|---|---|---|
| Spoofing | Stolen AppRole secret_id | Single-use + CIDR binding, short TTL, VW-005/VW-002 |
| Tampering | Attacker with storage access swaps ciphertexts | AES-GCM with path-bound AAD |
| Tampering | Root on a node edits/deletes audit entries | Hash chain + Ed25519 sig + off-node shipping + VW-006 |
| Repudiation | "I never read that secret" | Signed per-request audit entries |
| Info disclosure | Secrets in logs | Never log values; HMAC sensitive fields |
| DoS | Flooding the audit pipeline | Local WAL buffer, JetStream limits, fail-closed policy |
| Elevation | Responder compromise used to read secrets | Responder token is revoke/rotate-only |

**Out of scope:** malicious insiders holding T unseal shares; memory forensics on a running node; supply-chain attacks on Go modules (partially mitigated by `govulncheck`).

---

## 9. Roadmap & Task Checklist

> Phases are ordered. Each phase ends in a **runnable, demoable** state.
> Task format: `- [ ] ID — description — acceptance criteria`.
>
> **Strategy: vertical slice first (D-008).** Phase 1 builds a *thin* version of every plane
> (secrets → audit → stream → detect → respond) so the headline demo (§2.2) works early.
> Later phases deepen each plane. When a slice task says "basic", build only what the demo
> needs, and leave hooks (interfaces, TODO task IDs) for the later phase that completes it.
> The original layer-by-layer roadmap is in git history (commit `b33bfb1`).

### Phase 0 — Lean repo & scaffolding
- [x] P0.1 — Monorepo layout per §11, Go module `github.com/TuetrungNguyen/vaultwatch`, `Makefile` (`build, test, lint, up, down, certs`), `cmd/vw-server` serving `/v1/sys/health` — `make build` succeeds, health returns 200 (done 2026-12-22, commit 2bc5b75)
- [x] P0.2 — Docker Compose with **vw-server, NATS (JetStream), Postgres 16 only** (D-009); multi-stage non-root vw-server image; health checks — `make up` starts all containers healthy (done 2026-12-22, commit efd0a81)
- [x] P0.3 — GitHub Actions CI: `go vet`, `golangci-lint`, `go test -race`, `govulncheck`, `gosec`, image build — CI green (done 2026-12-22, commit 5e97d6c; green on `phase-0`, main after merge)
- [x] P0.4 — `make certs` via `cmd/vw-devca` (Go, stdlib `crypto/x509`): dev CA + server/client certs into gitignored `./.certs/` — certs verify against CA (done 2026-12-22, commit 95e9f4a)
- [x] P0.5 — README with pitch, architecture diagram, quickstart (done 2026-12-22, commit 8a0d2bb)

### Phase 1 — Vertical slice (MAIN DEMO, thin)
*Ends with: the stolen-credential demo from §2.2 working from the command line.*
- [ ] P1.1 — Storage interface + in-memory and Pebble backends, with tests
- [ ] P1.2 — Crypto: AES-256-GCM seal/open with path-bound AAD, versioned keyring — tests incl. AAD-mismatch and tamper failures
- [ ] P1.3 — **Dev-mode seal**: single generated root key held in memory, `-dev` flag; sealed-mode middleware (503) in place for P2.1 — server refuses requests until unsealed
- [ ] P1.4 — Token auth (basic): create/lookup/revoke, SHA-256 hashed storage, TTL
- [ ] P1.5 — Policy engine (YAML, globs, deny-wins, path cleaning) — table-driven tests
- [ ] P1.6 — KV engine (basic): put/get latest/delete/list, encrypted with AAD
- [ ] P1.7 — Audit device: canonical JSON, hash chain, HMAC of sensitive fields, WAL with **group commit** (§5.6); `vw audit verify` detects an edited line
- [ ] P1.8 — Lease manager (basic): expiry heap, revoke, revoke-identity
- [ ] P1.9 — Database engine: Postgres role templates, `v-<role>-<hex>` usernames, revoke = `DROP ROLE` + `pg_terminate_backend`
- [ ] P1.10 — Audit shipper: WAL → JetStream `audit.<node>`, at-least-once with resume offset
- [ ] P1.11 — Postgres log shipper (`log_connections=on`) → `telemetry.pg.*`
- [ ] P1.12 — Normalizer → `events.*` + Postgres `EventStore`
- [ ] P1.13 — Minimal rule engine (`match` + `lineage` types) + correlator (NATS KV issue map) + rule **VW-002**
- [ ] P1.14 — gRPC `ResponseService.RevokeLease/RevokeIdentity` (proto in `api/proto/`), scoped responder token; `vw-responder` executes rule responses and records time-to-contain
- [ ] P1.15 — Minimal `vw` CLI: `login`, `kv get/put`, `creds get`, `audit verify`
- [ ] P1.16 — `scripts/attacks/stolen-cred.sh` (attacker container) + end-to-end test: stolen cred used from another container → lease revoked, session terminated, time-to-contain < 3s

### Phase 2 — Harden the core
- [ ] P2.1 — Shamir split/combine (GF(256)) + `operator init/unseal/seal`; dev mode no longer the default
- [ ] P2.2 — Signed audit checkpoints (Ed25519, every 256 entries / 100 ms, D-011), `/v1/sys/audit/keys`; `vw audit verify` checks signatures
- [ ] P2.3 — mTLS on public API, internal gRPC, and NATS (TLS 1.3, client certs from P0.4)
- [ ] P2.4 — KV versioning: `?version=N`, soft delete, destroy, `max_versions`, metadata list
- [ ] P2.5 — Token tree revocation, bound CIDRs, renew, max TTL
- [ ] P2.6 — AppRole auth (role_id/secret_id, single-use, CIDR binding)
- [ ] P2.7 — Full `vw` CLI (cobra): token, policy, operator, kv metadata commands
- [ ] P2.8 — Integration test: init → unseal (3 of 5) → policy → limited token → write → read → 403 on denied path → audit verify
- [ ] P2.9 — Audit WAL fail-closed behavior + alert when buffer > 80%

### Phase 3 — Detection breadth
- [ ] P3.1 — `threshold` rule type with sliding windows + `group_by`; rules VW-003, VW-005, VW-007
- [ ] P3.2 — `sequence` rule type + VW-004
- [ ] P3.3 — Canary (honeytoken) engine + VW-001
- [ ] P3.4 — `vw-chainverify` (continuous chain + checkpoint verification) + VW-006
- [ ] P3.5 — VW-008 (revoked credential still attempting login)
- [ ] P3.6 — Responder: alert dedupe, dry-run vs. enforce, actions `RotateSecret, LockRole, ExpireToken, BlockSource, FreezeWrites`
- [ ] P3.7 — Webhook/Slack notifier
- [ ] P3.8 — Detection tests: replay recorded event fixtures → expected alerts
- [ ] P3.9 — Prometheus metrics: time-to-contain histogram, consumer lag, audit buffer fill

### Phase F — Frontend (start after Phase 1; can run in parallel with Phases 2–3)
- [ ] F.1 — Next.js app scaffold (TS, Tailwind, DaisyUI), Dockerfile, added to compose
- [ ] F.2 — BFF auth: login → httpOnly session cookie; server-side vw-server client; CSRF + CSP middleware
- [ ] F.3 — Overview page (health, seal status, counters)
- [ ] F.4 — Secrets browser with masked values + audited reveal
- [ ] F.5 — Leases page with manual revoke
- [ ] F.6 — Alerts live feed via SSE (BFF subscribes to `alerts.>`)
- [ ] F.7 — Alert investigation page + React Flow lineage graph
- [ ] F.8 — Audit page with per-node chain verification status
- [ ] F.9 — Detections page (enable/disable, enforce/dry-run)
- [ ] F.10 — `/demo` attack simulator page
- [ ] F.11 — Policies page with YAML editor + validation
- [ ] F.12 — Playwright E2E tests for login, reveal, alert flow

### Phase 4 — HA & scale
- [ ] P4.1 — Raft FSM over storage; 3-node compose profile (fallback if short on time: etcd storage backend, see D-012)
- [ ] P4.2 — Request forwarding to leader; lease manager leader-only + rebuild on failover
- [ ] P4.3 — Chaos test: kill leader during lease revocation → revocation completes
- [ ] P4.4 — k6 load tests: secret reads/sec, events/sec through pipeline; record p50/p95/p99
- [ ] P4.5 — ClickHouse `EventStore` implementation, **only if P4.4 shows Postgres is the bottleneck** (record the numbers either way in §10)
- [ ] P4.6 — MinIO archive of hourly event/audit segments with first/last hash

### Phase 5 — Show your work
- [ ] P5.1 — `docs/threat-model.md` (full STRIDE per trust boundary, with diagrams)
- [ ] P5.2 — `docs/adr/` — formal ADRs for the major decisions in §12
- [ ] P5.3 — Publish load-test results (from P4.4) in README
- [ ] P5.4 — Self-pentest report `docs/pentest.md` (findings → fixes → retest)
- [ ] P5.5 — Recorded demo GIF/video in README
- [ ] P5.6 — Blog-style write-up `docs/writeup.md`
- [ ] P5.7 — OIDC login for dashboard (stretch)

### Phase 6 — Stretch
- [ ] P6.1 — Kubernetes manifests / Helm chart; Kubernetes service-account auth method
- [ ] P6.2 — Mock AWS STS-style dynamic credentials engine
- [ ] P6.3 — Kafka backend option behind the stream interface
- [ ] P6.4 — ML-free anomaly baseline (per-identity typical paths/hours)
- [ ] P6.5 — `pg_stat_activity` polling as a backup lineage signal

---
## 10. Implementation Notes (what actually exists)

> Describe the **real** code here, not the plan. Update it whenever a task is completed.
> For each component: status, key files, how it works, and any deviations from the spec.

| Component | Status | Key files | Notes |
|---|---|---|---|
| Repo scaffolding | Done (P0) | `Makefile`, `go.mod`, `.golangci.yml`, `.github/workflows/ci.yml` | `make help` lists targets. CI runs on every branch push: test (race + coverage), lint (golangci-lint v2), security (govulncheck + gosec), docker (build + smoke test). Lint uses `std-error-handling` preset so deferred `Close()` needn't be checked |
| HTTP server skeleton | Done (P0) | `internal/server/server.go`, `cmd/vw-server/main.go` | stdlib `net/http` ServeMux with method patterns (`GET /v1/sys/health`); hardened timeouts; security headers middleware (no-store, nosniff, DENY, CSP). `-healthcheck` flag lets the distroless image probe itself. Graceful shutdown on SIGTERM. chi not added yet: stdlib routing is enough so far (revisit in P1) |
| CLI skeleton | Done (P0) | `cmd/vw/main.go` | `vw version`, `vw status` ($VW_ADDR, validated as http(s) URL). Plain `os.Args` switch until cobra in P2.7 |
| Dev CA | Done (P0) | `internal/devca/`, `cmd/vw-devca/main.go` | ECDSA P-256, 128-bit random serials, CA has MaxPathLen 0, leaves never outlive CA, keys PKCS#8 with 0600 perms, atomic writes. Idempotent (reuses existing CA unless `-force`). Components list in `internal/devca/components.go`: vw-server (server auth; SANs vw-server, localhost, 127.0.0.1, ::1), vw-cli, vw-responder, dashboard (client auth). Tests include a real TLS 1.3 mTLS handshake |
| Local stack | Done (P0) | `deploy/compose/docker-compose.yml`, `deploy/docker/vw-server.Dockerfile` | vw-server (distroless nonroot, read-only rootfs, cap_drop ALL, ~17 MB), NATS 2.10 with JetStream, Postgres 16 with `log_connections=on`. Ports bound to 127.0.0.1. `make env` writes `.env` with a random `POSTGRES_PASSWORD` (0600, gitignored) |
| Storage | Not started | — | — |
| Crypto / keyring | Not started | — | — |
| Seal / unseal | Not started | — | — |
| Auth (token, approle) | Not started | — | — |
| Policy engine | Not started | — | — |
| KV engine | Not started | — | — |
| Database engine | Not started | — | — |
| Canary engine | Not started | — | — |
| Lease manager | Not started | — | — |
| Audit device | Not started | — | — |
| CLI | Not started | — | — |
| Shipper(s) | Not started | — | — |
| Normalizer | Not started | — | — |
| Detector / rules | Not started | — | — |
| Correlator | Not started | — | — |
| Chain verifier | Not started | — | — |
| Responder | Not started | — | — |
| Dashboard | Not started | — | — |
| Raft HA | Not started | — | — |

### 10.1 Environment notes for agents
- **Cloud (Claude Code) containers:** the Docker daemon is not running by default. Start it with `dockerd > /tmp/dockerd.log 2>&1 &`, wait a few seconds, then `make up` works.
- `govulncheck` cannot reach `vuln.go.dev` from the cloud container's network allowlist; rely on the CI `security` job for it.
- `golangci-lint` is not preinstalled: `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest`, then add `$(go env GOPATH)/bin` to PATH.
- Work happens on phase branches (`phase-0`, `phase-1`, ...); CI runs on every push. Merge to `main` when a phase is done.

---

## 11. Repository Layout (target)

```
vaultwatch/
├── AGENTS.md                 # this file
├── CLAUDE.md                 # points Claude Code at AGENTS.md
├── README.md
├── Makefile
├── go.mod
├── deploy/
│   ├── compose/              # docker-compose.yml, profiles (single, ha, demo)
│   └── k8s/                  # Phase 7
├── api/
│   └── proto/                # gRPC definitions (ResponseService, ...)
├── cmd/
│   ├── vw/                   # CLI
│   ├── vw-server/
│   ├── vw-shipper/
│   ├── vw-normalizer/
│   ├── vw-detector/
│   ├── vw-correlator/
│   ├── vw-chainverify/
│   └── vw-responder/
├── internal/
│   ├── storage/  crypto/  shamir/  seal/
│   ├── auth/  policy/  lease/  audit/
│   ├── engines/{kv,database,canary}/
│   ├── server/               # HTTP + gRPC handlers
│   ├── stream/               # NATS abstraction
│   ├── events/               # normalized schema
│   ├── detect/               # rule engine
│   └── respond/              # playbooks
├── rules/                    # VW-xxx.yaml detection rules
├── web/                      # Next.js dashboard
├── scripts/
│   └── attacks/              # demo attack scripts
├── testdata/                 # fixtures (fake keys only)
└── docs/
    ├── adr/
    ├── threat-model.md
    ├── pentest.md
    └── writeup.md
```

---

## 12. Decision Log

> Add an entry for every meaningful design choice or change of plan. Never delete entries;
> mark superseded ones. Promote important ones to `docs/adr/` in Phase 5 (P5.2).

| # | Date | Decision | Alternatives | Rationale | Status |
|---|---|---|---|---|---|
| D-001 | 2026-12-22 | Go for all backend services | Rust | Author fluency, stdlib crypto, hashicorp/raft ecosystem | Accepted |
| D-002 | 2026-12-22 | NATS JetStream for streaming | Kafka, RabbitMQ | Go-native, light to run locally, has KV store for correlator state. Kafka kept as P6.3 | Accepted |
| D-003 | 2026-12-22 | Per-node audit hash chains | Single global chain via Raft | Avoids putting audit writes through consensus; simpler verification | Accepted |
| D-004 | 2026-12-22 | Secrets plane CP, detection plane AP | All-AP | Secret consistency > availability; detection tolerates lag | Accepted |
| D-005 | 2026-12-22 | Dashboard uses BFF; browser never holds vw tokens | SPA with tokens in browser | Prevents token theft via XSS | Accepted |
| D-006 | 2026-12-22 | Policies in YAML, not HCL | HCL | Fewer dependencies, familiar to reviewers | Accepted |
| D-007 | 2026-12-22 | Single-node first, Raft in Phase 5 | Raft from day one | Delivers a demoable product sooner; storage interface keeps it swappable | Accepted (Raft now Phase 4, per D-008) |
| D-008 | 2026-12-22 | **Vertical slice first**: Phase 1 builds a thin version of every plane so the stolen-credential demo works early; later phases deepen | Layer-by-layer phases (original roadmap, commit `b33bfb1`) | Original order reached the headline demo at ~60% of total effort; slice reaches it at ~25% (rough estimate) and surfaces integration problems early | Accepted |
| D-009 | 2026-12-22 | Start with Postgres + NATS only; events in Postgres behind `EventStore` interface; ClickHouse + MinIO deferred to Phase 4 and only if load tests justify | All five services from day one | Less to run and debug early; Postgres already required for dynamic creds | Accepted |
| D-010 | 2026-12-22 | Audit WAL uses group commit (single writer, one fsync per batch of ≤128 entries / 2 ms) | fsync per request | Same durability guarantee per request; fsync cost shared, so throughput under concurrency is much higher | Accepted |
| D-011 | 2026-12-22 | Sign audit checkpoints (chain head every 256 entries / 100 ms) instead of every entry | Ed25519 signature per entry | Certificate Transparency model: same tamper evidence via the hash chain, far less signing work | Accepted |
| D-012 | 2026-12-22 | Keep hashicorp/raft for HA; etcd storage backend is the documented fallback | etcd as primary backend; OpenBao instead of own secrets plane | Raft FSM shows more depth; etcd is familiar and faster to ship if time is short. OpenBao rejected: removes the core of the project | Accepted |
| D-013 | 2026-12-22 | Dev cert generator written in Go (`cmd/vw-devca`) | `step` CLI | No extra install; demonstrates x509 knowledge (resolves Q1) | Accepted |

---

## 13. Open Questions

- [x] Q1 — Use the `step` CLI for dev certs, or a small Go cert generator? → Go generator (D-013)
- [ ] Q2 — Should the BFF be the Next.js server only, or a small Go service (reuses the Go client, easier SSE fan-out)?
- [ ] Q3 — Audit WAL default when full: fail-closed for all requests, or only for writes?
- [ ] Q4 — Project name final? ("VaultWatch" is a working name.)

---

## 14. Changelog

> One line per session: `YYYY-MM-DD — <agent/human> — <what changed> — <tasks touched>`

- 2026-12-22 — Claude — Created AGENTS.md with full plan, specs, roadmap; repo initialized — (none)
- 2026-12-22 — Claude — Re-planned roadmap to vertical slice (D-008); lean infra (D-009); audit group commit + signed checkpoints (D-010, D-011); HA fallback (D-012); Go dev CA (D-013); updated §3, §4, §5.6, §6.5, §9 — (none)
- 2026-12-22 — Claude — Completed Phase 0 on branch `phase-0`: Go skeleton + health endpoint, CLI, Makefile, lean compose stack, CI (green), dev CA, README; added §10.1 environment notes — P0.1–P0.5
