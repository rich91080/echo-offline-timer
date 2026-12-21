package echoaddon

import (
	"context"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

func TestFaceStyleKeepsApprovedControlPositions(t *testing.T) {
	for _, tc := range []struct {
		style   faceStyle
		timerX  [2]float64
		timerY  float64
		faceBox [4]float64
	}{
		{originalStyle, [2]float64{.29, .53}, .78, [4]float64{.79, .03, .19, .11}},
		{pixelatedStyle, [2]float64{.21, .61}, .86, [4]float64{.815, .03, .165, .11}},
		{smoothStyle, [2]float64{.21, .61}, .86, [4]float64{.815, .03, .165, .11}},
	} {
		t.Run(string(tc.style), func(t *testing.T) {
			state := faceState{style: tc.style, voice: addonapi.VoiceIdle, feedback: "Timer set"}
			want := map[string][4]float64{
				"timer_1m": {tc.timerX[0], tc.timerY, .18, .12}, "timer_5m": {tc.timerX[1], tc.timerY, .18, .12},
				"face_picker": tc.faceBox, "voice_status": {.39, .61, .22, .08}, "status": {.32, .69, .36, .06},
			}
			assertFaceSlotPositions(t, faceScene(state), want)
			state.picking = true
			delete(want, "timer_1m")
			delete(want, "timer_5m")
			delete(want, "face_picker")
			for i, id := range []string{"face_original", "face_pixelated", "face_smooth", "face_cancel"} {
				want[id] = [4]float64{.0625 + float64(i)*.225, .78, .20, .12}
			}
			assertFaceSlotPositions(t, faceScene(state), want)
		})
	}
}

func TestStyledFaceNormalPresetTouchesStillStartTimers(t *testing.T) {
	for _, style := range []faceStyle{pixelatedStyle, smoothStyle} {
		t.Run(string(style), func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("TECHO5_ADDON_STATE", dir)
			if err := saveFaceStyle(dir, style); err != nil {
				t.Fatal(err)
			}
			for _, preset := range []struct {
				id       string
				duration time.Duration
			}{
				{"timer_1m", time.Minute}, {"timer_5m", 5 * time.Minute},
			} {
				t.Run(preset.id, func(t *testing.T) {
					r := &faceRuntimeFixture{recordingTimer: recordingTimer{id: "local:test"}}
					screen := make(chan addonapi.ScreenEvent, 1)
					screen <- addonapi.ScreenEvent{Event: addonapi.EventTouch, Touch: addonapi.TouchEvent{On: addonapi.OnPage, ID: preset.id}}
					close(screen)
					_ = RunFace(context.Background(), r, nil, screen, nil)
					awake, _, _, _ := styleFrames(style)
					if len(r.scenes) != 2 || r.scenes[0].Image != awake || !hasFaceSlot(r.scenes[0], preset.id) {
						t.Fatalf("expected %s on the normal %s scene followed by timer feedback", preset.id, style)
					}
					if r.calls != 1 || r.duration != preset.duration {
						t.Fatalf("timer starts: %d, duration %v; want one start at %v", r.calls, r.duration, preset.duration)
					}
				})
			}
		})
	}
}

func assertFaceSlotPositions(t *testing.T, page addonapi.Block, want map[string][4]float64) {
	t.Helper()
	if len(page.Slots) != len(want) {
		t.Errorf("got %d slots, want %d", len(page.Slots), len(want))
	}
	for _, slot := range page.Slots {
		if box, ok := want[slot.ID]; !ok || slot.Box != box {
			t.Errorf("slot %s at %v, want %v (expected: %t)", slot.ID, slot.Box, box, ok)
		}
	}
}
