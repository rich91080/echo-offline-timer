# Echo offline timer + face styles for TECHO5

This is the **v0.4.0 source**. The previous signed v0.3.0 release provided the blinking two-eye face. v0.4.0 still requires its own signed catalog entry and a separate Show trial.

The **Face** picker offers **Original**, **Pixelated**, and **Smooth**, each with open and closed eye poses. The choice is saved locally. The face blinks briefly about every ten seconds when shown and holds its eyes closed after two minutes of visible inactivity. Doze is an expression, not a display power setting; TECHO5 still controls the night clock and screen-off behavior. The **1 minute** and **5 minutes** timer presets stay on the normal face and page. Opening the picker temporarily hides them; choosing a style or tapping **Cancel** restores them. The face shows voice phases, not transcripts or reply text.

## Permissions and limits

`src/echoaddon/addon.json` declares API 1, 32 MB, `screen`, `screen.face`, `timers`, `voice.events`, and `looks: true`. It requests no raw microphone, Home Assistant, network port, root, transcript or model permission. The add-on does not implement a complete voice assistant. Timers do not survive an add-on daemon restart. Home Assistant speech, if configured separately, remains PC/VM-backed.

Host tests check the pinned canvas validator, image budget, style selection and persistence, Cancel, ignored preset taps while the picker is open, phase-only rendering, and doze/preemption. An offline layout simulation checks the Show 5 placements. These checks and the ARM cross-build do not replace hardware observation.

## Build from source

The CI workflow checks out TECHO5 source commit `5f3afbb9ba187f0a36eda3fb9ac4ae98b82bf205` at `.tools/techo5-v1.6.76` and installs Go 1.27.5. From `src/echoaddon` after that checkout:

```sh
go test ./...
go vet ./...
mkdir -p ../../dist
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 GOFLAGS=-buildvcs=false go build -trimpath -o ../../dist/echo-offline-timer-arm ./cmd/echo-offline-timer
```

Manual CI dispatch uploads unsigned artifacts only. A pushed `v*` tag triggers the public release workflow; its binary and manifest are still **unsigned by the TECHO5 maintainer**. A separate maintainer review and signed catalog update, followed by owner-approved device installation and physical tests, are required for the supported add-on route. Do not copy an unsigned ELF to an installed add-on or expect a hand-run program to receive add-on API permissions. A new source release does not automatically change the version running on a device.

MIT licensed (see `LICENSE` and `src/echoaddon/LICENSE`). This repository contains only the add-on's public source, tests, image assets and release workflow, not the private Project ECHO tree or its credentials.