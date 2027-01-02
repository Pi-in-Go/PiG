# bark-notify: push an iPhone notification when a run settles

A Go factory extension that sends a [Bark](https://bark.day.app) push when a run
settles, built as a worked example of three things that are easy to get wrong:

1. **`agent_settled`, not `turn_end`.** `turn_end` fires once per model turn, so
   a prompt that makes five tool calls would push six times. `agent_settled`
   fires once, after the answer, retries and queued follow-ups.
2. **Settings are extension flags.** `--bark-sound`, `--bark-level`,
   `--bark-volume`, `--bark-group`, `--bark-url`, `--bark-key-file`,
   `--bark-min-seconds`, `--bark-call`, `--bark-notify-aborted`,
   `--bark-quiet`, `--bark-dry-run` and `--bark-key`, each with a
   `PIG_BARK_*` environment fallback, so nothing personal is compiled in.
3. **A side effect never fails the session.** A missing key, an HTTP error or a
   Bark `code` other than 200 becomes a footer warning, and the run keeps its
   own result.

`agent_start` and `turn_end` record the run start and the last assistant text;
the notification body is that text flattened to one line (280 runes) plus the
run duration. Aborted runs are skipped unless `--bark-notify-aborted` is set.

## Structure

| File | Purpose |
|------|---------|
| `go.mod` | Go module and SDK dependency |
| `extension.go` | `Extension() *sdk.Extension` factory, flags and event handlers |
| `extension_test.go` | pure unit tests: payload, key file, text flattening, HTTP via `httptest` |

## Validate or run

```bash
pig install --validate-only --json examples/extensions/bark-notify
pig -e examples/extensions/bark-notify --bark-dry-run --bark-key=test
```

`--bark-dry-run` prints the title and the exact JSON body to standard error and
sends nothing, so the example is testable without a device key:

```text
pig-bark: dry run key=set PiG: tmp
{"body":"done (46s)","group":"pig","level":"critical","sound":"minuet","title":"PiG: tmp","volume":10}
```

## Test

```bash
go test ./examples/extensions/bark-notify
```

The tests use `httptest`, so they need no network and no key.
