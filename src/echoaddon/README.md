# Echo offline timer — v0.4.0

See the [top-level README](../../README.md) for controls, permissions, build instructions, and release status.

`art/render.py` regenerates the four embedded Pixelated and Smooth frames using Pillow. The Original artwork is unchanged. Building the Go add-on does not require Python or Pillow.

`go test ./...` covers the framed daemon picker flow, saved choice on reconnect, normal controls, delayed preset events, doze and preemption. No test contacts a Show or starts a real timer.
