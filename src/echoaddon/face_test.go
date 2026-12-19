package echoaddon

import (
	"bytes"
	"context"
	"sync"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

type faceRuntimeFixture struct {
	recordingTimer
	voice                addonapi.VoiceEvent
	face                 addonapi.FaceStatus
	voiceStatuses        []addonapi.VoiceEvent
	faceStatuses         []addonapi.FaceStatus
	statusReads          chan<- struct{}
	voiceStatusCalls     int
	voiceStatusBlockCall int
	voiceStatusStarted   chan<- struct{}
	voiceStatusRelease   <-chan struct{}
	faceMu               sync.Mutex
}

func sceneTextByID(block addonapi.Block, id string) string {
	if block.ID == id {
		return block.Text
	}
	for _, child := range block.Children {
		if text := sceneTextByID(child, id); text != "" {
			return text
		}
	}
	for _, slot := range block.Slots {
		if slot.ID == id {
			return slot.Block.Text
		}
		if text := sceneTextByID(slot.Block, id); text != "" {
			return text
		}
	}
	return ""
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
	r.faceMu.Lock()
	defer r.faceMu.Unlock()
	return r.face, nil
}
func (r *faceRuntimeFixture) setFace(status addonapi.FaceStatus) {
	r.faceMu.Lock()
	r.face = status
	r.faceMu.Unlock()
}
func (r *faceRuntimeFixture) VoiceStatus(context.Context) (addonapi.VoiceEvent, error) {
	if r.statusReads != nil {
		r.statusReads <- struct{}{}
	}
	r.voiceStatusCalls++
	if r.voiceStatusCalls == r.voiceStatusBlockCall {
		if r.voiceStatusStarted != nil {
			r.voiceStatusStarted <- struct{}{}
		}
		if r.voiceStatusRelease != nil {
			<-r.voiceStatusRelease
		}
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
func (r *faceRuntimeFixture) Err() error            { return nil }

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

func TestStatusRaceSuppressesVoiceAndReturnDrawButKeepsTouchDrawer(t *testing.T) {
	shown := addonapi.FaceStatus{Chosen: true, Shown: true, Reason: addonapi.FaceReasonShown}
	hidden := addonapi.FaceStatus{Chosen: true, Shown: false, Reason: addonapi.FaceReasonPreempted}
	faceEventData, err := addonapi.Marshal(shown)
	if err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name string
		run  func(context.Context, FaceRuntime, *faceState, addonapi.Event) error
	}{
		{name: "voice_event", run: func(ctx context.Context, runtime FaceRuntime, state *faceState, _ addonapi.Event) error {
			return handleVoiceEvent(ctx, runtime, state, addonapi.VoiceEvent{State: addonapi.VoiceListening})
		}},
		{name: "face_return", run: handleFaceEvent},
	} {
		t.Run(test.name, func(t *testing.T) {
			started := make(chan struct{}, 1)
			release := make(chan struct{})
			runtime := &faceRuntimeFixture{
				recordingTimer:       recordingTimer{id: "local:race"},
				voice:                addonapi.VoiceEvent{State: addonapi.VoiceListening},
				face:                 shown,
				voiceStatusBlockCall: 1,
				voiceStatusStarted:   started,
				voiceStatusRelease:   release,
			}
			state := faceState{shown: true, voice: addonapi.VoiceIdle}
			if err := publishPage(context.Background(), runtime, state); err != nil {
				t.Fatal(err)
			}

			event := addonapi.Event{Event: addonapi.EventFaceState, Data: faceEventData}
			done := make(chan error, 1)
			go func() { done <- test.run(context.Background(), runtime, &state, event) }()
			select {
			case <-started:
			case <-time.After(500 * time.Millisecond):
				t.Fatal("VoiceStatus did not block")
			}
			runtime.setFace(hidden)
			close(release)
			if err := <-done; err != nil {
				t.Fatalf("status race returned error: %v", err)
			}
			if got := len(runtime.scenes); got != 1 {
				t.Fatalf("stale status drew %d scenes; want only the initial scene.set", got)
			}
			if state.shown {
				t.Fatal("state remained shown after authoritative preemption")
			}

			reply := HandleLocalTouch(context.Background(), addonapi.TouchEvent{On: addonapi.OnPage, ID: "timer_1m"}, runtime)
			if reply.Status != "timer_set" {
				t.Fatalf("touch drawer timer failed: %+v", reply)
			}
			if err := publishPage(context.Background(), runtime, faceState{voice: state.voice, feedback: reply.Text}); err != nil {
				t.Fatalf("touch drawer feedback failed: %v", err)
			}
			if got := len(runtime.scenes); got != 2 {
				t.Fatalf("touch drawer published %d scenes; want one feedback scene", got)
			}
			feedback := runtime.scenes[1]
			if !hasFaceSlot(feedback, "timer_1m") || !hasFaceSlot(feedback, "timer_5m") {
				t.Fatal("touch drawer feedback dropped timer buttons")
			}
		})
	}
}

func hasFaceSlot(page addonapi.Block, id string) bool {
	for _, slot := range page.Slots {
		if slot.ID == id {
			return true
		}
	}
	return false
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
	if got := sceneTextByID(runtime.scenes[0], "voice_status"); got != "Listening" {
		t.Fatalf("voice scene = %q, want Listening", got)
	}
}

func TestFacePageIsShow5CanvasWithEyesStatusAndTimers(t *testing.T) {
	page := facePage(addonapi.VoiceIdle, "")
	if page.Type != addonapi.BlockCanvas {
		t.Fatalf("face root = %q, want canvas", page.Type)
	}
	if page.Image == "" {
		t.Fatal("face canvas has no static background image")
	}
	want := map[string]bool{"timer_1m": false, "timer_5m": false, "voice_status": false}
	for _, slot := range page.Slots {
		if _, ok := want[slot.ID]; ok {
			want[slot.ID] = true
		}
	}
	for id, found := range want {
		if !found {
			t.Fatalf("face canvas is missing slot %q", id)
		}
	}
	if err := addonapi.ValidCanvas(page, addonapi.LookOptions{Width: 960, Height: 480, Face: true}, nil); err != nil {
		t.Fatalf("pinned Show 5 canvas validation failed: %v", err)
	}
	look, err := addonapi.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if err := addonapi.ValidLook(look, map[string][]byte{"face_bg.png": faceBackgroundPNG}, addonapi.LookOptions{Width: 960, Height: 480, Face: true}); err != nil {
		t.Fatalf("pinned look pack validation failed: %v", err)
	}
}

func TestFacePageWithTimerFeedbackValidatesAgainstShow5Look(t *testing.T) {
	page := facePage(addonapi.VoiceListening, "Timer set for 1 minute.")
	if got := sceneTextByID(page, "status"); got != "Timer set for 1 minute." {
		t.Fatalf("feedback missing: %q", got)
	}
	look, err := addonapi.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if err := addonapi.ValidLook(look, map[string][]byte{"face_bg.png": faceBackgroundPNG}, addonapi.LookOptions{Width: 960, Height: 480, Face: true}); err != nil {
		t.Fatalf("feedback look is invalid: %v", err)
	}
}

func TestFaceFramesAndRepresentativeCanvasesValidateAgainstShow5Look(t *testing.T) {
	if len(faceBackgroundPNG) == 0 || len(faceEyesClosedPNG) == 0 {
		t.Fatal("both embedded face images must be non-empty")
	}
	if bytes.Equal(faceBackgroundPNG, faceEyesClosedPNG) {
		t.Fatal("open and closed face images must be distinct")
	}
	for _, image := range [][]byte{faceBackgroundPNG, faceEyesClosedPNG} {
		if err := addonapi.ImageBytes(image); err != nil {
			t.Fatalf("embedded face image is invalid: %v", err)
		}
	}

	for _, test := range []struct {
		name  string
		image string
		data  []byte
	}{
		{name: "open", image: faceImageName, data: faceBackgroundPNG},
		{name: "closed", image: faceEyesClosedName, data: faceEyesClosedPNG},
	} {
		t.Run(test.name, func(t *testing.T) {
			page := facePageWithImage(test.image, addonapi.VoiceIdle, "")
			if err := addonapi.ValidCanvas(page, addonapi.LookOptions{Width: 960, Height: 480, Face: true}, nil); err != nil {
				t.Fatalf("%s canvas validation failed: %v", test.name, err)
			}
			look, err := addonapi.Marshal(page)
			if err != nil {
				t.Fatal(err)
			}
			if err := addonapi.ValidLook(look, map[string][]byte{
				faceImageName:      faceBackgroundPNG,
				faceEyesClosedName: faceEyesClosedPNG,
			}, addonapi.LookOptions{Width: 960, Height: 480, Face: true}); err != nil {
				t.Fatalf("%s look validation failed: %v", test.name, err)
			}
		})
	}
}

func TestBlinkStopsWhenFaceIsHiddenAndReturnsOpenForTouch(t *testing.T) {
	oldInterval, oldDuration := faceBlinkInterval, faceBlinkDuration
	faceBlinkInterval, faceBlinkDuration = 20*time.Millisecond, 8*time.Millisecond
	t.Cleanup(func() { faceBlinkInterval, faceBlinkDuration = oldInterval, oldDuration })

	runtime := &faceRuntimeFixture{
		recordingTimer: recordingTimer{sceneSignals: make(chan addonapi.Block, 16), id: "local:blink"},
		voice:          addonapi.VoiceEvent{State: addonapi.VoiceIdle},
		faceStatuses: []addonapi.FaceStatus{
			{Chosen: true, Shown: true, Reason: addonapi.FaceReasonShown},
			{Chosen: true, Shown: true, Reason: addonapi.FaceReasonShown},
		},
		voiceStatuses: []addonapi.VoiceEvent{
			{State: addonapi.VoiceIdle},
			{State: addonapi.VoiceIdle},
		},
	}
	events := make(chan addonapi.Event)
	screen := make(chan addonapi.ScreenEvent)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runErr := make(chan error, 1)
	go func() { runErr <- RunFace(ctx, runtime, events, screen, nil) }()

	initial := waitForScene(t, runtime.sceneSignals)
	if initial.Image != faceImageName {
		t.Fatalf("initial face image = %q, want open image %q", initial.Image, faceImageName)
	}
	closed := waitForScene(t, runtime.sceneSignals)
	if closed.Image != faceEyesClosedName {
		t.Fatalf("blink image = %q, want closed image %q", closed.Image, faceEyesClosedName)
	}

	for _, hiddenStatus := range []addonapi.FaceStatus{
		{Chosen: true, Shown: false, Reason: addonapi.FaceReasonPreempted},
		{Chosen: true, Shown: false, Reason: addonapi.FaceReasonNight},
		{Chosen: true, Shown: false, Reason: addonapi.FaceReasonOff},
		{Chosen: false, Shown: false, Reason: addonapi.FaceReasonUnchosen},
	} {
		hidden, err := addonapi.Marshal(hiddenStatus)
		if err != nil {
			t.Fatal(err)
		}
		events <- addonapi.Event{Event: addonapi.EventFaceState, Data: hidden}
		assertNoScene(t, runtime.sceneSignals, 3*faceBlinkInterval+faceBlinkDuration)
	}

	shown, err := addonapi.Marshal(addonapi.FaceStatus{Chosen: true, Shown: true, Reason: addonapi.FaceReasonShown})
	if err != nil {
		t.Fatal(err)
	}
	events <- addonapi.Event{Event: addonapi.EventFaceState, Data: shown}
	returned := waitForScene(t, runtime.sceneSignals)
	if returned.Image != faceImageName {
		t.Fatalf("returned face image = %q, want open image %q", returned.Image, faceImageName)
	}

	screen <- addonapi.ScreenEvent{Event: addonapi.EventTouch, Touch: addonapi.TouchEvent{On: addonapi.OnPage, ID: "timer_1m"}}
	feedback := waitForScene(t, runtime.sceneSignals)
	if got := sceneTextByID(feedback, "status"); got != "Timer set for 1 minute." {
		t.Fatalf("touch feedback after re-show = %q", got)
	}
	if runtime.calls != 1 {
		t.Fatalf("timer calls after re-show = %d, want one", runtime.calls)
	}

	started := time.Now()
	cancel()
	select {
	case err := <-runErr:
		if err == nil {
			t.Fatal("canceled blink loop reported clean success")
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("blink loop did not cancel promptly")
	}
	if elapsed := time.Since(started); elapsed > 200*time.Millisecond {
		t.Fatalf("blink cancellation took %v", elapsed)
	}
}

func TestBlinkRereadsAuthoritativeFaceBeforeDrawing(t *testing.T) {
	oldInterval, oldDuration := faceBlinkInterval, faceBlinkDuration
	faceBlinkInterval, faceBlinkDuration = 20*time.Millisecond, 8*time.Millisecond
	t.Cleanup(func() { faceBlinkInterval, faceBlinkDuration = oldInterval, oldDuration })

	runtime := &faceRuntimeFixture{
		recordingTimer: recordingTimer{sceneSignals: make(chan addonapi.Block, 4)},
		voice:          addonapi.VoiceEvent{State: addonapi.VoiceIdle},
		faceStatuses: []addonapi.FaceStatus{
			{Chosen: true, Shown: true, Reason: addonapi.FaceReasonShown},
			{Chosen: true, Shown: false, Reason: addonapi.FaceReasonPreempted},
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan addonapi.Event)
	runErr := make(chan error, 1)
	go func() { runErr <- RunFace(ctx, runtime, events, nil, nil) }()
	initial := waitForScene(t, runtime.sceneSignals)
	if initial.Image != faceImageName {
		t.Fatalf("initial image = %q", initial.Image)
	}
	// The daemon can preempt the face before its face.state event reaches this
	// add-on. A ready blink timer must query status, not draw from stale state.
	assertNoScene(t, runtime.sceneSignals, 3*faceBlinkInterval)
	cancel()
	select {
	case <-runErr:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("blink loop did not cancel")
	}
}

func waitForScene(t *testing.T, scenes <-chan addonapi.Block) addonapi.Block {
	t.Helper()
	select {
	case scene := <-scenes:
		return scene
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timed out waiting for scene")
		return addonapi.Block{}
	}
}

func assertNoScene(t *testing.T, scenes <-chan addonapi.Block, duration time.Duration) {
	t.Helper()
	select {
	case scene := <-scenes:
		t.Fatalf("unexpected hidden-face scene with image %q", scene.Image)
	case <-time.After(duration):
	}
}

// A fresh installation starts unchosen. Its Add-ons drawer page must still
// exist before an owner can decide whether to select it as the home face.
func TestUnchosenFaceStillPublishesTimerDrawerPage(t *testing.T) {
	runtime := &faceRuntimeFixture{
		voice: addonapi.VoiceEvent{State: addonapi.VoiceIdle},
		face:  addonapi.FaceStatus{Reason: addonapi.FaceReasonUnchosen},
	}
	if err := RunFace(context.Background(), runtime, nil, nil, nil); err == nil {
		t.Fatal("closed daemon streams were reported as a clean exit")
	}
	if len(runtime.scenes) != 1 {
		t.Fatalf("unchosen face published %d pages; want initial drawer page", len(runtime.scenes))
	}
	if len(runtime.ops) != 3 || runtime.ops[0] != "image.put" || runtime.ops[1] != "image.put" || runtime.ops[2] != "scene.set" {
		t.Fatalf("initial image/scene operation order = %v", runtime.ops)
	}
	if len(runtime.images) != 2 || runtime.images[0] != faceImageName || runtime.images[1] != faceEyesClosedName {
		t.Fatalf("initial face images = %v", runtime.images)
	}
	page := runtime.scenes[0]
	if page.Type != addonapi.BlockCanvas || len(page.Slots) < 2 || page.Slots[0].ID != "timer_1m" || page.Slots[1].ID != "timer_5m" {
		t.Fatalf("timer controls absent while face unchosen: %+v", page)
	}
}

func TestUnchosenDrawerTouchStillStartsTimerAndShowsFeedback(t *testing.T) {
	runtime := &faceRuntimeFixture{
		recordingTimer: recordingTimer{id: "local:drawer"},
		voice:          addonapi.VoiceEvent{State: addonapi.VoiceIdle},
		face:           addonapi.FaceStatus{Reason: addonapi.FaceReasonUnchosen},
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
	if got := sceneTextByID(runtime.scenes[1], "status"); got != "Timer set for 1 minute." {
		t.Fatalf("drawer feedback = %q", got)
	}
}

// Opening the Add-ons page preempts the home face. That must not disable
// touchscreen buttons on the separately visible page.
func TestPreemptedHomeFaceStillHandlesOpenedPageTouch(t *testing.T) {
	runtime := &faceRuntimeFixture{
		recordingTimer: recordingTimer{id: "local:drawer"},
		voice:          addonapi.VoiceEvent{State: addonapi.VoiceIdle},
		face:           addonapi.FaceStatus{Chosen: true, Shown: true, Reason: addonapi.FaceReasonShown},
	}
	preempt, err := addonapi.Marshal(addonapi.FaceStatus{Chosen: true, Shown: false, Reason: addonapi.FaceReasonPreempted})
	if err != nil {
		t.Fatal(err)
	}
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
	if got := sceneTextByID(runtime.scenes[1], "status"); got != "Timer set for 1 minute." {
		t.Fatalf("preempted drawer feedback = %q", got)
	}
}
