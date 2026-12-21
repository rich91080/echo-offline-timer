package echoaddon

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

func TestEveryStyleFitsShow5CanvasAndSharedImageBudget(t *testing.T) {
	budget := 0
	for _, style := range []faceStyle{originalStyle, pixelatedStyle, smoothStyle} {
		awake, closed, a, b := styleFrames(style)
		if bytes.Equal(a, b) {
			t.Fatalf("%s has no distinct closed frame", style)
		}
		for name, data := range map[string][]byte{awake: a, closed: b} {
			im, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			budget += addonapi.ImageCost(im.Bounds().Dx(), im.Bounds().Dy(), len(data))
			if im.Bounds().Dx() != 2*im.Bounds().Dy() {
				t.Fatalf("%s aspect ratio changed", name)
			}
			if err := addonapi.ImageBytes(data); err != nil {
				t.Fatal(err)
			}
			for _, picking := range []bool{false, true} {
				state := faceState{picking: picking}
				page := facePageWithImage(name, addonapi.VoiceIdle, "")
				page.Slots = append(page.Slots, pickerSlots(state)...)
				look, err := addonapi.Marshal(page)
				if err != nil {
					t.Fatal(err)
				}
				if err := addonapi.ValidLook(look, map[string][]byte{name: data}, addonapi.LookOptions{Width: 960, Height: 480, Face: true}); err != nil {
					t.Fatalf("%s picker=%t: %v", name, picking, err)
				}
			}
		}
	}
	if budget > addonapi.MaxImageBudget {
		t.Fatalf("image budget exceeded: %d", budget)
	}
	t.Logf("all six frames cost %d of %d image-budget bytes", budget, addonapi.MaxImageBudget)
}

func TestUnexpectedStyleStateFallsBackToOriginal(t *testing.T) {
	dir := t.TempDir()
	for _, value := range []string{"", "pixelated\n", "not-a-style", string(bytes.Repeat([]byte{'x'}, 100))} {
		if err := os.WriteFile(filepath.Join(dir, "echo-face-style"), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		if got := readFaceStyle(dir); got != originalStyle {
			t.Fatalf("invalid persisted value selected %q", got)
		}
	}
}

func TestFacePickerSelectsThreeStylesWithoutStartingTimer(t *testing.T) {
	t.Setenv("TECHO5_ADDON_STATE", t.TempDir())
	ctx := context.Background()
	run := func(ids ...string) *faceRuntimeFixture {
		runtime := &faceRuntimeFixture{face: addonapi.FaceStatus{Reason: addonapi.FaceReasonUnchosen}}
		screen := make(chan addonapi.ScreenEvent, len(ids))
		for _, id := range ids {
			screen <- addonapi.ScreenEvent{Event: addonapi.EventTouch, Touch: addonapi.TouchEvent{On: addonapi.OnPage, ID: id}}
		}
		close(screen)
		_ = RunFace(ctx, runtime, nil, screen, nil)
		if runtime.calls != 0 {
			t.Fatalf("style touches started %d timers", runtime.calls)
		}
		return runtime
	}
	runtime := run("face_picker", "face_pixelated", "face_picker", "face_smooth", "face_picker", "face_original", "face_picker", "face_smooth")
	if !hasFaceSlot(runtime.scenes[0], "face_picker") {
		t.Fatal("drawer has no face picker")
	}
	if len(runtime.scenes) != 9 {
		t.Fatalf("got %d scenes, want 9", len(runtime.scenes))
	}
	for _, id := range []string{"face_original", "face_pixelated", "face_smooth"} {
		if !hasFaceSlot(runtime.scenes[1], id) {
			t.Fatalf("picker missing %s", id)
		}
	}
	for i, want := range map[int]string{0: "face_bg", 2: "pixelated_awake", 4: "smooth_awake", 6: "face_bg", 8: "smooth_awake"} {
		if runtime.scenes[i].Image != want {
			t.Fatalf("scene %d image=%q want %q", i, runtime.scenes[i].Image, want)
		}
		for _, id := range []string{"timer_1m", "timer_5m"} {
			if !hasFaceSlot(runtime.scenes[i], id) {
				t.Fatalf("scene %d lost %s", i, id)
			}
		}
	}
	reopened := run()
	if reopened.scenes[0].Image != "smooth_awake" {
		t.Fatal("choice did not survive restart")
	}
}

func TestDozeDoesNotDrawAfterAuthoritativePreemption(t *testing.T) {
	old := faceDozeAfter
	faceDozeAfter = 25 * time.Millisecond
	defer func() { faceDozeAfter = old }()
	for _, reason := range []string{addonapi.FaceReasonPreempted, addonapi.FaceReasonNight, addonapi.FaceReasonOff} {
		t.Run(reason, func(t *testing.T) { assertDozeSuppressed(t, reason) })
	}
}

func assertDozeSuppressed(t *testing.T, reason string) {
	t.Helper()
	reads := make(chan struct{}, 8)
	r := &faceRuntimeFixture{
		recordingTimer: recordingTimer{sceneSignals: make(chan addonapi.Block, 8)},
		statusReads:    reads,
		faceStatuses: []addonapi.FaceStatus{
			{Chosen: true, Shown: true, Reason: addonapi.FaceReasonShown}, {Chosen: true, Shown: false, Reason: reason},
		},
		voice: addonapi.VoiceEvent{State: addonapi.VoiceIdle},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- RunFace(ctx, r, make(chan addonapi.Event), nil, nil) }()
	defer func() { cancel(); <-done }()
	waitForScene(t, r.sceneSignals)
	for range 3 { // startup face and voice, then the doze deadline's face recheck
		select {
		case <-reads:
		case <-time.After(500 * time.Millisecond):
			t.Fatal("doze deadline did not recheck authoritative face status")
		}
	}
	assertNoScene(t, r.sceneSignals, 3*faceDozeAfter)
}

func TestPickerDiscardsQueuedPresetTaps(t *testing.T) {
	r := &faceRuntimeFixture{recordingTimer: recordingTimer{id: "local:test"}}
	screen := make(chan addonapi.ScreenEvent, 3)
	for _, id := range []string{"face_picker", "timer_1m", "timer_5m"} {
		screen <- addonapi.ScreenEvent{Event: addonapi.EventTouch, Touch: addonapi.TouchEvent{On: addonapi.OnPage, ID: id}}
	}
	close(screen)
	_ = RunFace(context.Background(), r, nil, screen, nil)
	if r.calls != 0 {
		t.Fatalf("queued preset taps started %d timers while the picker was open", r.calls)
	}
	if len(r.scenes) != 2 {
		t.Fatalf("queued taps published %d scenes, want two", len(r.scenes))
	}
}

func TestVisibleIdleDozeHoldsClosedUntilActivity(t *testing.T) {
	old := faceDozeAfter
	faceDozeAfter = 30 * time.Millisecond
	defer func() { faceDozeAfter = old }()
	r := &faceRuntimeFixture{recordingTimer: recordingTimer{sceneSignals: make(chan addonapi.Block, 8), id: "local:test"}, face: addonapi.FaceStatus{Chosen: true, Shown: true}, voice: addonapi.VoiceEvent{State: addonapi.VoiceIdle}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	screen := make(chan addonapi.ScreenEvent)
	done := make(chan error, 1)
	go func() { done <- RunFace(ctx, r, nil, screen, nil) }()
	defer func() { cancel(); <-done }()
	if s := waitForScene(t, r.sceneSignals); s.Image != faceImageName {
		t.Fatalf("initial frame: %s", s.Image)
	}
	if s := waitForScene(t, r.sceneSignals); s.Image != faceEyesClosedName || sceneTextByID(s, "voice_status") != "Dozing" {
		t.Fatalf("not dozing: %s %q", s.Image, sceneTextByID(s, "voice_status"))
	}
	assertNoScene(t, r.sceneSignals, 2*faceDozeAfter)
	screen <- addonapi.ScreenEvent{Event: addonapi.EventTouch, Touch: addonapi.TouchEvent{On: addonapi.OnPage, ID: "face_picker"}}
	if s := waitForScene(t, r.sceneSignals); s.Image != faceImageName {
		t.Fatalf("did not wake: %s", s.Image)
	}
}
