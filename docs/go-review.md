# Go review, October 13, 2026

English · [简体中文](go-review.zh-CN.md) · [Documentation](README.md)

The review covered the protocol packages, service catalogs, response lifecycle, three HTTP integrations, and developer tooling. The team resolved [eight findings](go-review-fixes.md). The [review record](go-review-results.json) contains the original observations and measurements.

## What the review checked

| Question | Evidence |
| --- | --- |
| Can a consumer import the core without framework modules? | Dependency inspection and isolated consumer builds |
| Who owns a body on failure? | Close counters, early read termination, timeout and panic tests |
| Can published state change during a read? | Concurrent snapshot replacement and race tests |
| Can an advertised REST resource be requested? | Template, matrix, pixel, and dimension checks |
| Does allocation grow with rejected input? | List limits, candidate counts, and allocation benchmarks |

The host controls connection deadlines. The callback must cooperate with cancellation. The transport must finish a plan even when it sends no body.

## Measurements

On an Apple M4 with Go 1.27.0, the team recorded 26 successful check groups, comments on 128 of 128 exported declarations, and 1,439 of 1,703 statements covered, or 84.5%. Selected tests passed five race-enabled repetitions.

```bash
./scripts/check.sh --consumers

go test -race -count=5 \
  -run 'TestTimeout|TestObserver|TestBusinessTimeout|TestError|TestFinish|TestFixed|TestDimensionReserved|TestRESTCandidate' \
  ./server ./wmts ./examples/internal/nethttp
```

See [the test report](test-report.md) for module and fuzz counts.
