# Echo offline timer + two-eye face for TECHO5

This is a **v0.3.0 source candidate**, not an installed or signed add-on version. The existing v0.2.0 signed Show-family catalog build displays a text-and-timer page; selecting that Clock style cannot reveal the two-eye artwork in this candidate. The candidate has not been rendered on or installed to a Show 5.

The add-on offers an owner-selectable daytime home face through `screen.face` and a `look1` canvas. Two embedded 960×480 images show cyan eyes open and closed; while the chosen face is visible, a local timer briefly closes the eyes about every ten seconds. Synchronous device calls may extend a closed frame. Night clock, screensaver, other pages and display off can override the face, so eyes are not expected in true sleep. The Add-ons drawer page retains **1 minute** and **5 minutes** touch controls and visible timer success/error feedback, even when the home face is not selected or is preempted. Touch uses TECHO5's local `timer.start` API. The face shows only Ready/Listening/Thinking/Replying phases, never transcript or reply text.

## Permissions and limits

`src/echoaddon/addon.json` declares API 1, 32 MB, `screen`, `screen.face`, `timers`, `voice.events`, and `looks: true`. It requests no raw microphone, Home Assistant, network port, root, transcript or model permission. The add-on does not implement a complete voice assistant. Timers do not survive an add-on daemon restart. Home Assistant speech, if configured separately, remains PC/VM-backed.

Host tests check the canvas and look validators, image upload order, touch and error recovery, phase-only display, blink lifecycle and face preemption. The pinned Linux fake renderer was not available on the Windows build host; neither a validated canvas nor a cross-built ARM binary proves the final Show pixels, touch, ring or runtime behavior.

## Build from source

The CI workflow checks out TECHO5 source commit `5f3afbb9ba187f0a36eda3fb9ac4ae98b82bf205` at `.tools/techo5-v1.6.76` and installs Go 1.27.5. From `src/echoaddon` after that checkout:

```sh
go test ./...
go vet ./...
mkdir -p ../../dist
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 GOFLAGS=-buildvcs=false go build -trimpath -o ../../dist/echo-offline-timer-arm ./cmd/echo-offline-timer
```

Manual CI dispatch uploads unsigned artifacts only. A pushed `v*` tag triggers the public release workflow; its binary and manifest are still **unsigned by the TECHO5 maintainer**. A separate maintainer review and signed catalog update, followed by owner-approved device installation and physical tests, are required for the supported add-on route. Do not copy an unsigned ELF to an installed add-on or expect a hand-run program to receive add-on API permissions. A new candidate does not automatically replace or roll back the installed v0.2.0.

MIT licensed (see `LICENSE` and `src/echoaddon/LICENSE`). This repository contains only the add-on's public source, tests, image assets and release workflow, not the private Project ECHO tree or its credentials.