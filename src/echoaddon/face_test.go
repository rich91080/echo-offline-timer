package echoaddon

import (
	"context"
	"testing"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

type faceRuntimeFixture struct {
	recordingTimer
	voice         addonapi.VoiceEvent
	face          addonapi.FaceStatus
	voiceStatuses []addonapi.VoiceEvent
	faceStatuses  []addonapi.FaceStatus
	statusReads   chan<- struct{}
}

func (r *faceRuntimeFixture) FaceStatus(context.Context) (addonapi.FaceStatus, error) {
	if r.statusReads != nil {
		r.statusReads <- struct{}{}
	}
	if len(r.faceStatuses) > 0 {
		status := r.faceStatuses[0]
		if len(r.faceStatuses) > 1 {
			r.faceStatuses = r.faceStatuses[1:]
		}
		return status, nil
	}
	return r.face, nil
}
func (r *faceRuntimeFixture) VoiceStatus(context.Context) (addonapi.VoiceEvent, error) {
	if r.statusReads != nil {
		r.statusReads <- struct{}{}
	}
	if len(r.voiceStatuses) > 0 {
		status := r.voiceStatuses[0]
		if len(r.voiceStatuses) > 1 {
			r.voiceStatuses = r.voiceStatuses[1:]
		}
		return status, nil
	}
	return r.voice, nil
}
func (r *faceRuntimeFixture) Done() <-chan struct{} { return make(chan struct{}) }
func (r *faceRuntimeFixture) Err() error { return nil }

// Voice delivery can win the select before a concurrently queued face.state
// preemption. The authoritative face status must suppress that draw.
func TestVoiceFirstDeliverySkipsDrawForAuthoritativeHiddenFace(t *testing.T) {
	statusReads := make(chan struct{}, 4)
	runtime := &faceRuntimeFixture{
		voice: addonapi.VoiceEvent{State: addonapi.VoiceIdle},
		voiceStatuses: []addonapi.VoiceEvent{
			{State: addonapi.VoiceIdle},
			{State: addonapi.VoiceListening},
		},
		faceStatuses: []addonapi.FaceStatus{
			{Chosen: true, Shown: true, Reason: addonapi.FaceReasonShown},
			{Chosen: true, Shown: false, Reason: addonapi.FaceReasonPreempted},
		},
		statusReads: statusReads,
	}
	preempt, err := addonapi.Marshal(addonapi.FaceStatus{Chosen: true, Shown: false, Reason: addonapi.FaceReasonPreempted})
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan addonapi.Event)
	go func() {
		for i := 0; i < 3; i++ {
			<-statusReads
		}
		events <- addonapi.Event{Event: addonapi.EventFaceState, Data: preempt}
		close(events)
	}()
	voice := make(chan addonapi.VoiceEvent, 1)
	voice <- addonapi.VoiceEvent{State: addonapi.VoiceListening}
	close(voice)

	if err := RunFace(context.Background(), runtime, events, nil, voice); err == nil {
		t.Fatal("closed streams reported as clean")
	}
	if got := len(runtime.scenes); got != 1 {
		t.Fatalf("voice-first preemption drew %d scenes; want only initial scene.set", got)
	}
}

// A new turn can begin after a previous thinking phase even when an idle event was missed.
// The daemon's current status, not a local phase rank, must control the scene.
func TestNewVoiceTurnRendersListeningAfterThinking(t *testing.T) {
	runtime := &faceRuntimeFixture{
		voice: addonapi.VoiceEvent{State: addonapi.VoiceListening},
		face:  addonapi.FaceStatus{Chosen: true, Shown: true, Reason: addonapi.FaceReasonShown},
	}
	state := faceState{shown: true, voice: addonapi.VoiceThinking}
	if err := handleVoiceEvent(context.Background(), runtime, &state, addonapi.VoiceEvent{State: addonapi.VoiceListening}); err != nil {
		t.Fatal(err)
	}
	if state.voice != addonapi.VoiceListening || len(runtime.scenes) != 1 {
		t.Fatalf("new turn did not render Listening: state=%q scenes=%d", state.voice, len(runtime.scenes))
	}
	if got := runtime.scenes[0].Children[3].Text; got != "Listening" {
		t.Fatalf("voice scene = %q, want Listening", got)
	}
}

// A fresh installation starts unchosen. Its Add-ons drawer page must still
// exist before an owner can decide whether to select it as the home face.
func TestUnchosenFaceStillPublishesTimerDrawerPage(t *testing.T) {
	runtime := &faceRuntimeFixture{
		voice: addonapi.VoiceEvent{State: addonapi.VoiceIdle},
		face: addonapi.FaceStatus{Reason: addonapi.FaceReasonUnchosen},
	}
	if err := RunFace(context.Background(), runtime, nil, nil, nil); err == nil {
		t.Fatal("closed daemon streams were reported as a clean exit")
	}
	if len(runtime.scenes) != 1 {
		t.Fatalf("unchosen add-on published %d pages; want initial drawer page", len(runtime.scenes))
	}
	page := runtime.scenes[0]
	if page.Children[1].ID != "timer_1m" || page.Children[2].ID != "timer_5m" {
		t.Fatalf("timer controls absent while face unchosen: %+v", page)
	}
}

func TestUnchosenDrawerTouchStillStartsTimerAndShowsFeedback(t *testing.T) {
	runtime := &faceRuntimeFixture{
		recordingTimer: recordingTimer{id: "local:drawer"},
		voice: addonapi.VoiceEvent{State: addonapi.VoiceIdle},
		face: addonapi.FaceStatus{Reason: addonapi.FaceReasonUnchosen},
	}
	screen := make(chan addonapi.ScreenEvent, 1)
	screen <- addonapi.ScreenEvent{Event: addonapi.EventTouch, Touch: addonapi.TouchEvent{On: addonapi.OnPage, ID: "timer_1m"}}
	close(screen)
	if err := RunFace(context.Background(), runtime, nil, screen, nil); err == nil {
		t.Fatal("closed stream reported as clean")
	}
	if runtime.calls != 1 || len(runtime.scenes) != 2 {
		t.Fatalf("unchosen drawer touch: timer calls=%d pages=%d", runtime.calls, len(runtime.scenes))
	}
	if got := runtime.scenes[1].Children[len(runtime.scenes[1].Children)-1].Text; got != "Timer set for 1 minute." {
		t.Fatalf("drawer feedback = %q", got)
	}
}

// Opening the Add-ons page preempts the home face. That must not disable
// touchscreen buttons on the separately visible page.
func TestPreemptedHomeFaceStillHandlesOpenedPageTouch(t *testing.T) {
	runtime := &faceRuntimeFixture{
		recordingTimer: recordingTimer{id: "local:drawer"},
		voice: addonapi.VoiceEvent{State: addonapi.VoiceIdle},
		face: addonapi.FaceStatus{Chosen: true, Shown: true, Reason: addonapi.FaceReasonShown},
	}
	preempt, err := addonapi.Marshal(addonapi.FaceStatus{Chosen: true, Shown: false, Reason: addonapi.FaceReasonPreempted})
	if err != nil { t.Fatal(err) }
	events := make(chan addonapi.Event, 1)
	events <- addonapi.Event{Event: addonapi.EventFaceState, Data: preempt}
	close(events)
	screen := make(chan addonapi.ScreenEvent, 1)
	screen <- addonapi.ScreenEvent{Event: addonapi.EventTouch, Touch: addonapi.TouchEvent{On: addonapi.OnPage, ID: "timer_1m"}}
	close(screen)
	if err := RunFace(context.Background(), runtime, events, screen, nil); err == nil {
		t.Fatal("closed streams reported as clean")
	}
	if runtime.calls != 1 || len(runtime.scenes) != 2 {
		t.Fatalf("page touch while home face preempted: timer calls=%d pages=%d", runtime.calls, len(runtime.scenes))
	}
	if got := runtime.scenes[1].Children[len(runtime.scenes[1].Children)-1].Text; got != "Timer set for 1 minute." {
		t.Fatalf("preempted drawer feedback = %q", got)
	}
}
