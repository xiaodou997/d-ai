# Capacity and correctness checks

Run the storage benchmark on a disposable PostgreSQL instance with the same CPU,
memory, connection limit and storage class on both revisions. Set
`DAI_TEST_DATABASE_URL` to that instance and `DAI_TEST_DATABASE_STRICT=1`.
The harness creates its own schema, seeds 100,000 finished settlements, then
registers, seals, records delivery and posts requests for one tenant/user pair.
It checks both balances and the posted count. The fixed biller, absent upstream
and serial caller isolate the storage path. These numbers are not gateway RPS.

```sh
go test ./internal/ai/adapters/postgres -run '^$' -bench '^BenchmarkRequestSettlement$' -benchtime=50x -count=3
```

For a deployment decision, replay an anonymized peak mix at fixed arrival rates
against an isolated release candidate. Keep model output, quotas, database
history, hot-tenant share and resource budgets equal. Include slow streams,
API-key changes, client disconnects, refunds, queued images, portal reads
and background workers. Compare completed and reconciled operations per second,
time to first meaningful output, P95/P99, oldest pending age, pool wait,
WAL, disk, RSS and CPU. Include timed-out and rejected arrivals. Run steady
state, burst recovery, dependency interruption and a 24-hour soak separately.
Rollback on ownership leaks, false stream success, any ledger mismatch, or
increasing queues at unchanged load. Perform schema changes in the existing
release maintenance window, including the rehearsal and backup checks.

For the first production observation use a read-only reporting connection
and a short peak window, then repeat for trough and incident windows. The
script emits only grouped counts and timings. It includes retained errors,
and distinguishes the final attempt's first output from ingress-to-first-byte.
A settlement-based sample excludes requests rejected before any financial
record exists. Cross-check it against the ingress HTTP counters, upstream
attempts and client observations before attributing a failure.

```sh
psql -X "$REPORTING_DATABASE_URL" -v window_start='2026-12-07T00:00:00Z' \
  -v window_end='2026-12-07T01:00:00Z' -f scripts/performance_baseline.sql
```

## 2026-12-08 local validation

Compared the v55 baseline at `6ae0442d` with the v56 application at
`f1022402` on an M1 Max, Go 1.27.4 and PostgreSQL 16.15 in Docker (one
CPU, 512 MiB, ordinary data volume, durability enabled). Each timed trial
registers, seals and updates delivery for 100 single-attempt requests from
one tenant/user pair, then posts in batches of 50. Each trial checks both
balances and the posted count. It uses fixed pricing and excludes HTTP,
authentication, planning, model latency and real payment providers.

| Trial design | v55 posted/s | v56 posted/s | Interpretation |
| --- | --- | --- | --- |
| New schema and 100k finished fixtures for each run, after the full integration suite | 19.27, 25.19 | 36.99, 7.30 | High dispersion; the slow run was real. No per-run IO data was captured for that trial. |
| Fresh server, same preseeded 100k-row ledger, four rounds per revision | 27.38, 35.44, 32.16, 25.76 | 51.10, 54.55, 61.73, 79.99 | 400 divided by combined elapsed time gives **29.71 vs 60.06 posted/s**, about **2.02×**. |

For the second series, seed and checkpoint once, keep the same ledger and
pool limit, give each round fresh accounts, and switch the index predicate
outside the timed window. The binary and corresponding predicate alternate in
ABBA/BAAB order. The PostgreSQL checkpoint counters stayed unchanged during the
timed rounds; WAL sync time still varied. This measures the storage changes
together. The speedup cannot be assigned to the worker or extrapolated to
production traffic.

- **Posting lag.** In two rounds of 12 spaced, sequential arrivals to a local
  worker, median seal-to-post lag was 379/387 ms before and 10.0/6.3 ms after.
  Other processes still rely on polling if no local wake is available.
- **Candidate screening.** Two 30-iteration runs against real Redis: 32
  independent direct routes took 6.77–7.78 ms before and 2.17–2.25 ms after;
  128 took 33.53–36.73 ms before and 8.41–8.44 ms after. No speedup established
  for one route. Final atomic admission is still performed separately.
- **Portal totals.** Switching tabs before the same scoped summary completes
  produces two list reads and one summary read. Explicit refresh starts a new
  read. Sequential navigation still fetches fresh totals. An alternate SQL
  query that removed diagnostic joins did not show a repeatable gain and was
  discarded.
- **Release checks.** All Go packages, focused race tests, Portal typecheck,
  482 frontend tests and the embedded build passed. An isolated release binary
  served the Portal, info, health, readiness and metrics. An authenticated
  request with no configured model route returned 503 and produced one waived
  error record with zero tenant charge.

Production mixed-load capacity, P99, quota ceilings, 24-hour soak, migration
lock/disk peaks and relative failure rate remain release gates. The SQL rollout
must use the normal backup and migration procedure; its transaction can need
space for both old and new index storage until commit.

The baseline reports sample counts and P99 from stored positive timings.
`gateway_first_byte` measures gateway ingress to first response-byte marking;
`final_attempt_first` measures effective output relative to the last upstream
send. Neither measures rendering at the client. For retries the script sums
the recorded durations of earlier sends only when all their positive ordinals
and timings are present. Negative ordinals are skips. Requests without retained
attempt detail do not enter this breakdown, and traffic is classified by the
last retained send's upstream kind. This does not reconstruct capacity limits
or the full eligible candidate list at request time.

The final cash-obligation totals cover pending and review across all partitions
at the report snapshot. Known uncovered amounts sum each payer's open due in
excess of its own positive posted balance. Unknown balances are separate, and
tenant and user rows must be interpreted independently.

The live candidate sample covers up to 256 unsealed keys with an unexpired
lease, oldest expiry first, at the time the script runs. It counts stored
price-map entries without exposing keys or prices. Report the coverage count;
a missing detail or null map is unknown. Long requests can be overrepresented.
Do not interpret these numbers as send-time concurrency settings or as a
traffic-weighted historical distribution.

## Candidate price-map registration follow-up

On PostgreSQL 16.15 (one CPU, 512 MiB), compared `81dc42ba` and `d0214963`
in ABBA order. Each round used 36 serial register/seal/delivery lifecycles per
candidate count in a fresh test schema. The fixture uses real PostgreSQL and a
waived settlement. It checks that each winning price reaches the financial
row. pgx tracing counts the full recovery-price map bound to the detail insert
only. The bound bytes exclude wire framing, the winning price and other SQL.

| Priced candidates | Baseline → final map binds and bytes per lifecycle | Baseline mean ms/op in two runs | Final mean ms/op in two runs |
| --- | --- | --- | --- |
| 1 | 3 × 1,205 → 3 × 1,205 | 55.89, 14.90 | 13.72, 18.77 |
| 32 | 113,541 → 37,847 (3 binds → 1) | 24.16, 24.93 | 18.98, 22.81 |
| 128 | 453,957 → 151,319 (3 binds → 1) | 33.42, 33.76 | 24.90, 24.66 |

For 128 candidates, Go allocations fell from 2.45–2.56 MB to 1.04–1.10 MB per
lifecycle. The single-candidate numbers were noisy, including a slower trial
with an earlier lookup design. Zero/one candidate keeps the original insert
path. The full-map optimization requires a matching database key, owner,
cutoff and execution detail. Missing detail still goes through durable
registration. A 100k-row synthetic history used primary-key index scans for
both generic and custom lookup plans. No schema migration is required.

```sh
go test ./internal/ai/adapters/postgres -run '^$' -bench '^BenchmarkRequestSnapshotDelivery$' -benchtime=36x -count=2 -benchmem
```

**Route screening decision.** In the local September sample, 85 retained sends
used direct accounts. Joining the sends to backup-time active direct targets
and model bindings in the same group gave one capped target for 80 sends and
three for five sends. This is not a historical configuration snapshot at send
time. Two local real-Redis runs of 100 healthy capacity-limited selections
each gave selection P99 of 0.77–0.95 ms at one candidate, 2.18–2.26 ms at
three, and 23.00–31.76 ms at 32. Routing and atomic acquisition are unchanged.
Check current peak traffic before changing the high-fanout path. This data
does not establish an end-to-end throughput or availability multiplier.

## API Key and subscription posting

Compare `ed279cb1` with `a55727c4` for the metered paths. Key and subscription
IDs on the settlement are text. A lookup accepts only the exact canonical
text that previously matched the UUID column. Charge and refund now bind a
native UUID. The subscription debit returns both post-update window starts
and the actual per-window debits in the same UPDATE. Refunds still require
sufficient total usage and reverse a window only if its saved start matches
and it has not expired. The journal, cache invalidation and transaction
boundaries are unchanged. No schema migration or additional index is needed.

```sh
go test ./internal/ai/adapters/postgres -run '^$' -bench '^BenchmarkMeteredSettlement$' -benchtime=120x -count=2
```

This benchmark needs `DAI_TEST_DATABASE_URL`, `DAI_TEST_DATABASE_STRICT=1`
and `DAI_TEST_REDIS_ADDR` for disposable local services. It exercises a cache
miss, key lookup and cache fill, registration, seal, late delivery, posting and
eviction. Fixed pricing isolates the metered storage path. It checks both cash
balances, Key quota, subscription counters and the journals by request ID.

**Final short-block comparison.** PostgreSQL 16.15 (one CPU, 512 MiB, data
volume, durability enabled) and Redis 7.4 on the same host. Each cardinality
uses the same database for both binaries, initialized once with 10,000
finished settlement records. Each 24-request block excludes four warm-up
requests from timing and includes them in the accounting checks. Order within
pairs is balanced and shuffled. Throughput is completed postings divided by
combined elapsed time. P99 uses the pooled timed request durations for each
revision. These are serial synthetic requests with no live model or payment
provider and do not establish production capacity.

| Records per meter table | Mode | Timed requests per revision | Posted/s, baseline → final | P99 ms, baseline → final |
|---:|---|---:|---:|---:|
| 40 | Key | 480 | 58.28 → 65.20 | 37.53 → 33.48 |
| 40 | Key + subscription | 240 | 56.54 → 55.67 | 37.82 → 34.83 |
| 30,000 | Key | 480 | 33.22 → 44.26 | 62.02 → 57.03 |
| 30,000 | Key + subscription | 240 | 17.65 → 31.95 | 139.55 → 103.60 |

At 30,000 rows both generic and custom plans used the primary keys for the
new charges and refunds. The old Key update and subscription locking lookup
each filtered out 29,999 rows. Small-table timings varied across runs.
An earlier Key variant lost throughput at 40 rows. A separate experiment
combining daily totals with the posting update did not show a consistent tail
benefit and was excluded. Keep representative peak traffic, per-meter P99,
journals and settlement backlog as release checks.

The final code passed the full Go suite and focused race checks in a separate
checkout. Tests cover noncanonical and missing IDs, rollback on insufficient
usage, exact window receipts, disabled and independently expired windows,
refund after rollover or expiry, duplicate delivery/refund, and concurrent
debit. An initial parallel run timed out during setup of an unrelated auth
test schema. It passed on the strict serial rerun with the original timeout.

## Point lookups on request-record partitions

Compare `47233aa8` with `546af608` on PostgreSQL 16.15 with one CPU and
512 MiB of RAM. The synthetic history contains 91,200 settlements across
three populated months and 30,000 attempts across three populated days.
The administrator's attempt query binds the exact settlement timestamp
and uses the existing `(created_at, request_id, ordinal)` primary key.
The refund transaction uses the registration timestamp to find and lock
the settlement. If there is no match, it retries the original lookup by ID
inside the same transaction. Both paths use `FOR UPDATE`. No migration or
additional index is required.

Prepared generic SQL plans were measured in ABBA order with 16 warm
executions per round. Refund row locks were rolled back after measurement.

| Statement | Median execution time across rounds, ms | Shared buffers hit | Rows removed by filters |
| --- | ---: | ---: | ---: |
| Administrator attempt detail | 1.374–1.430 → 0.030–0.050 | 309 → 3 | 29,999 → 0 |
| Refund row lock with a matching registration | 5.724–6.720 → 0.038–0.040 | 2,288 → 9 | 91,199 → 0 |

The full Go storage calls used PostgreSQL's default plan selection and the
same database. Each revision ran eight interleaved blocks of 30 calls per
operation. The first six calls in each block warmed the statements and
were excluded from timings. Each refund used a fresh settlement and its
two balance journal entries were verified. The detail check included the
existing settlement lookup and response projection. These are serial storage
timings without HTTP, authentication, or live traffic.

| Storage call | Timed calls per revision | Median ms | P95 ms |
| --- | ---: | ---: | ---: |
| Administrator detail | 192 | 11.92 → 10.29 | 14.91 → 12.92 |
| Refund with a matching registration | 192 | 12.94 → 5.60 | 16.77 → 10.54 |
| Refund with no settlement | 192 | 7.61 → 8.04 | 9.26 → 9.92 |

The missing-settlement case pays for one extra lookup. Separate regression
tests verify that missing and stale registrations still resolve older
settlements, concurrent retries produce only one refund, and tenant views
omit attempt detail. The existing separated database role test covers the
refund under the billing role. A diagnostic run forcing generic plans for
every storage statement hit the 45-second block timeout during baseline
administrator detail reads. The table uses the default plan selection and
the statement-level comparison forces generic plans only for the measured
statement.
