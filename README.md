# Echo offline face + touch timers (TECHO5 source candidate)

Host-tested, **undeployed** add-on for TECHO5 v1.6.76 on a Checkers Echo Show 5. Its Add-ons drawer page has 1- and 5-minute timer buttons; the owner may optionally select its home face. It displays only Ready/Listening/Thinking/Replying voice phases, never transcripts or reply text. It calls the local TECHO5 `timer.start` API on touch and shows success/error feedback. It does not use Home Assistant, a microphone capability, a model, an account, or a network port. This is not the finished Project ECHO companion.

**No signed catalog entry exists.** This source archive is not installable by itself. Do not copy the binary to a device expecting add-on API rights. Publication and device installation require upstream maintainer review/signing, an exact pinned release, owner Allow consent and separately scoped approval for any connectivity or device write.

## Build from this source

The CI workflow checks out TECHO5 source commit `5f3afbb9ba187f0a36eda3fb9ac4ae98b82bf205` at `.tools/techo5-v1.6.76`, then runs Go 1.27.5 tests, vet and a static Linux ARMv7 build. The module `src/echoaddon/go.mod` uses that pinned local checkout. From `src/echoaddon`:

```sh
go test ./...
go vet ./...
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 GOFLAGS=-buildvcs=false go build -trimpath -o ../../dist/echo-offline-timer-arm ./cmd/echo-offline-timer
```

The workflow's manual-dispatch path uploads **unsigned** build artifacts only. [Manual CI run 49707112188](https://github.com/rich91080/echo-offline-timer/actions/runs/49707112188) passed tests, vet and the static ARM build; the downloaded binary and `addon.json` matched the reviewed host build and source, and `SHA256SUMS` verified. The [`v0.2.0` release](https://github.com/rich91080/echo-offline-timer/releases/tag/v0.2.0) was built and published by [tag-triggered CI run 49709173723](https://github.com/rich91080/echo-offline-timer/actions/runs/49709173723); the published ARM binary, manifest and checksums were downloaded and verified against the reviewed build. The release is unsigned by the TECHO5 maintainer and **not** a catalog listing or an on-device test. Do not install it by copying its binary or mistake it for the complete Project ECHO companion.

## Permissions and limits

`src/echoaddon/addon.json` v0.2.0 declares exactly `screen`, `screen.face`, `timers`, and `voice.events`; `api: 1`, 32 MB, no ports or root. The owner must select the home face; the Add-ons page can remain available without that choice. No raw mic, wake, transcripts or Home Assistant capability is requested. Timers may not persist across daemon restarts. Host fake-daemon tests do not prove Checkers screen, audio, timer-ring or target runtime behavior.

MIT licensed (see `LICENSE` and `src/echoaddon/LICENSE`). This allowlisted source candidate contains no binaries, credentials, device identifiers, firmware, backups, generated audio, or private project history.
