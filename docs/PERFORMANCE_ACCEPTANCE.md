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
