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
