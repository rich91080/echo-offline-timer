# Echo offline timer — two-eye face candidate

This directory contains a **v0.3.0 source candidate** for TECHO5 v1.6.76. The previously installed signed v0.2.0 Show-family version is the text-and-buttons page; this candidate is not installed, signed or device-tested.

The `screen.face` home page uses a `look1` canvas with embedded open/closed 960×480 PNGs. It retains the 1-minute and 5-minute local touch timers, visible success/error feedback and a routed Add-ons drawer page even if the owner-selectable home face is unchosen or preempted. It renders only Ready/Listening/Thinking/Replying voice phases, not speech transcripts or reply text. `addon.json` declares `screen`, `screen.face`, `timers`, `voice.events` and `looks: true`; it declares no ports, root, raw mic, Home Assistant or network capability.

When the chosen face is shown, a bounded timer closes both eyes for a nominal 300 ms approximately every ten seconds, then restores the open frame. A synchronous device call can delay the reopen; that duration is not guaranteed. The timer cancels on preemption, night, off, unchosen status and shutdown. A fresh `face.status` read immediately before unsolicited scenes suppresses a stale draw if preemption occurs during a blocking status call. Night clock, screensaver and display off override the daytime face.

The runtime registers screen and voice watches before its initial scene, uploads both images before drawing, and re-queries authoritative face/voice status on return. Drawer touches remain active during home-face preemption. A failed `timer.start` shows an error without closing the event loop. Daemon disconnect is reported as an error.

## Host checks

After checking out the pinned TECHO5 source at `../../.tools/techo5-v1.6.76` and making Go 1.27.5 available, run in this directory:

```sh
GOFLAGS=-buildvcs=false go test ./...
GOFLAGS=-buildvcs=false go vet ./...
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 GOFLAGS=-buildvcs=false go build -trimpath -o ../../dist/echo-offline-timer-arm ./cmd/echo-offline-timer
```

The tests cover pinned `ValidCanvas`, `ValidLook`, image validation, ordered `image.put` before `scene.set`, status with timer feedback, touch recovery, blink cancellation and face preemption including status changes during blocking calls. Host tests and an ARM cross-build do not prove a rendered Show face or on-device timer ring. A signed catalog update and separate owner-approved installation are needed before physical verification; an unsigned binary cannot be substituted for the installed add-on.