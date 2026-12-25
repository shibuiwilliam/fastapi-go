# WebSocket conformance (Autobahn TestSuite)

Records the results of checking `internal/wsproto` (frame reading and writing, permessage-deflate, and the close handshake), the WebSocket layer in `core` built on it, and `uvicorn.Run` with the fuzzingclient of Autobahn TestSuite. The conformance of the HTTP server side is in [`conformance.md`](conformance.md), and the differences in compatibility are in [`compat.md`](compat.md).

Related: P9-07 in PLAN.

## 1. Conclusion

All 517 cases of the fuzzingclient `full` spec (cases 1 to 7, 9, 10, 12, and 13, including permessage-deflate) were **OK, NON-STRICT, or INFORMATIONAL** (0 FAILED, UNIMPLEMENTED, WRONG CODE, and so on). The breakdown is 507 OK, 7 NON-STRICT, and 3 INFORMATIONAL. There was one change to the main code: the decoder in `internal/wsproto` now validates the UTF-8 of text frames without waiting for the whole frame to arrive (§5. 6.4.3 and 6.4.4 changed from NON-STRICT to OK). The reasons for the 10 NON-STRICT and INFORMATIONAL cases are given in §5.

## 2. How it works

| File | Role |
|---|---|
| `compat/autobahn/main.go` | Echo server. It handles `/` with `fastapi.WebSocketRoute` and returns text and binary messages as they are. It is served by `uvicorn.Run` (permessage-deflate is enabled by default) |
| `compat/autobahn/fuzzingclient.json` | `full` spec. Cases 1 to 10, 12, and 13 (`11.*` does not exist in Autobahn) |
| `compat/autobahn/fuzzingclient-quick.json` | `quick` spec. The 355 cases of `full` without 9 (large messages), 12.4, 12.5, and 13.4 to 13.7. It finishes in about 3 minutes |
| `compat/autobahn/check/` | Reads `reports/clients/index.json` and fails if any case has a `behavior` or `behaviorClose` other than OK, NON-STRICT, or INFORMATIONAL. It also checks the number of cases that should have run (see below) |
| `scripts/autobahn.sh` | Builds the echo server, runs it under docker, runs `wstest -m fuzzingclient` from `crossbario/autobahn-testsuite`, and judges the result with `check` |
| `make autobahn` | Calls `scripts/autobahn.sh` (`AUTOBAHN_SPEC=quick` selects the `quick` spec). Not included in `make verify` |
| `.github/workflows/autobahn.yml` | Only `workflow_dispatch` (choose `full` or `quick`) and a weekly schedule. Uploads the report as an artifact |

To make the echo server work, `*fastapi.WebSocket` gained `ReceiveMessage(ctx) (data []byte, binary bool, err error)` (equivalent to Starlette's `receive()`. It returns the next message of any type). `ReceiveText` and `ReceiveBytes` discard messages of the other type and return an error, so they cannot be used for echoes or proxies where the type cannot be fixed in advance. Because this adds to the public API, it requires review and an entry in `docs/design/api.md` (§7).

### Notes on running

- **Run the echo server in a container too.** At first the server ran on the host, and the container connected through `host.docker.internal`. On Docker Desktop (macOS) this path randomly stopped during a run, and wstest printed `Connection to ... failed (User timeout caused connection failure.)` and **stopped there**. The position where it stopped differed from run to run (it was reproduced at 6.1.2, 9.1.3, 9.7.2, 12.1.15, and so on), and nothing appeared in the server log. This is not a server bug. When the same binary runs in a linux container and the test suite connects to it on the same docker network, all 517 cases pass without a single disconnect. Rather than creating another path that uses `host.docker.internal`, the script always runs in this configuration.
- **Do not miss an early stop.** wstest exits with code 0 even when the connection fails, and it writes an `index.json` that contains only the cases that ran up to that point. So that this state is not judged as "all OK", the script counts the cases that should have run from `Cases = [...]` in the wstest output, and confirms that the count matches the number of entries in `index.json` with `check -expected N` (a test of `check` covers the failure for too few cases).
- The image is linux/amd64 only, and on an arm64 host it runs under emulation. For that reason, the `full` spec takes 5 to 6 minutes (the total case duration is 325 seconds, and cases 12 and 13 with permessage-deflate take just under 300 seconds of it).

## 3. Execution environment

| Item | Value |
|---|---|
| Date run | 2026-12-24 |
| CPU / OS | Apple M5 Max, macOS 27.2 (arm64) |
| Go | go1.26.2 darwin/arm64 (the server is built from the same source with `GOOS=linux GOARCH=arm64`) |
| Test suite | `crossbario/autobahn-testsuite:latest` (`sha256:b0475418d42a…`, wstest. Emulated linux/amd64) |
| docker | Docker Desktop 29.9.3 |
| Target | Working tree (up to P9-06. Includes changes not yet committed) |
| Server settings | `uvicorn.Config{LogLevel: "warning", NoAccessLog: true, WSMaxSize: 64 MiB}`. Everything else uses the defaults (permessage-deflate enabled, ping interval 20 seconds) |

`WSMaxSize` is set to 64 MiB because case 9 sends a 16 MiB message. (The default of 16 MiB is also large enough, but a margin was added.)

## 4. Results

Results of `make autobahn` (`full`):

| Group | Content | Cases | OK | NON-STRICT | INFORMATIONAL |
|---|---|---:|---:|---:|---:|
| 1 | Framing | 16 | 16 | 0 | 0 |
| 2 | Pings / Pongs | 11 | 11 | 0 | 0 |
| 3 | Reserved bits | 7 | 5 | 2 | 0 |
| 4 | Opcodes | 10 | 6 | 4 | 0 |
| 5 | Fragmentation | 20 | 19 | 1 | 0 |
| 6 | UTF-8 handling | 145 | 145 | 0 | 0 |
| 7 | Close handling | 37 | 34 | 0 | 3 |
| 9 | Limits / performance (up to 16 MiB) | 54 | 54 | 0 | 0 |
| 10 | Auto-Fragmentation | 1 | 1 | 0 | 0 |
| 12 | WebSocket compression (permessage-deflate, payload) | 90 | 90 | 0 | 0 |
| 13 | WebSocket compression (permessage-deflate, combinations of parameters) | 126 | 126 | 0 | 0 |
| Total | | 517 | 507 | 7 | 3 |

`behaviorClose` (the judgment of the close handshake) was OK or INFORMATIONAL in every case. The `quick` spec has 355 cases. When it was run before the decoder fix, the result was 343 OK, 9 NON-STRICT, and 3 INFORMATIONAL (this includes 6.4.3 and 6.4.4, which become OK after the fix. The cases are the same as in `full`).

## 5. NON-STRICT and INFORMATIONAL cases

Autobahn describes NON-STRICT as "correct as a reading of the RFC, but not the strictest behavior", and INFORMATIONAL as "the specification does not define the result". None of them are treated as failures.

| Case | Judgment | Content and reason |
|---|---|---|
| 3.2, 3.3 | NON-STRICT | Sends a frame with RSV ≠ 0 after a small text message. The connection closes with 1002 (correct), but it closes before "the first message's echo arrives", which is a condition for OK, so the echo did not arrive |
| 4.1.3, 4.1.4, 4.2.3, 4.2.4 | NON-STRICT | The same pattern, using reserved opcodes (data 5 and 6, control 11 and 14, and so on). It closes with 1002, and the echo of the first message does not arrive |
| 5.15 | NON-STRICT | A continuation frame with no preceding message. It closes with 1002. The echo of the preceding fragmented message does not arrive |
| 7.1.6 | INFORMATIONAL | Sends close right after a 256 KiB message. It processed the close first and did not return the message echo (the spec says this is implementation-defined) |
| 7.13.1, 7.13.2 | INFORMATIONAL | Close codes out of range (5000 for 7.13.1, and 65535 for 7.13.2). The spec does not define the behavior. The server closed with 1002 |

The NON-STRICT results for 3.2 to 5.15 come from the server failing the connection as soon as it reads a frame that violates the protocol, without waiting for the echo of earlier messages that the handler has not yet sent. RFC 6455 §7.1.7 requires that a violation be detected and the connection be failed immediately (Fail the WebSocket Connection). It does not require delivery of earlier messages.

## 6. How to run again

```sh
make autobahn                       # full (5 to 6 minutes. Requires docker)
AUTOBAHN_SPEC=quick make autobahn   # quick (about 3 minutes)
```

The HTML report is at `compat/autobahn/reports/clients/index.html` (it can be changed with `AUTOBAHN_REPORTS`. Already in `.gitignore`). The environment variables are described at the top of `scripts/autobahn.sh`. On GitHub Actions, run "Autobahn" from the Actions tab with `workflow_dispatch` (it also runs on the weekly schedule).

## 7. Notes and handoff

- `WebSocket.ReceiveMessage` is an addition to the public API. We ask the orchestrator to decide on the entry in `docs/design/api.md` (WebSocket section) and on whether to include an example in `examples/`. One line was added to `tools/facadegen/surface.txt`, and we confirmed that it matches the output of `go run ./tools/facadegen`.
- 6.4.3 and 6.4.4 were NON-STRICT in the first run. The cause was that `readPayload` in `internal/wsproto/decoder.go` read the whole frame payload (up to 1 MiB at a time) with `io.ReadFull` before validating UTF-8. For a client that sends one frame in pieces, the decoder did not react to the second piece (the invalid bytes) until the rest arrived. For text frames (without compression), the decoder now reads and validates each part as it arrives (`TestDecoderUTF8FailsFastInsideFrame`. It fails if the fix is removed). We ran `FuzzDecoder` and the other wsproto fuzz tests for 5 seconds each, and confirmed that `go test -race ./internal/wsproto` passes. The change to this decoder should be reviewed.
