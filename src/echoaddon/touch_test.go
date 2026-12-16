package echoaddon

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

func TestLocalTimerPageIsValidOnCheckers(t *testing.T) {
	page := LocalTimerPage()
	if err := addonapi.ValidScene(addonapi.OnPage, page, nil); err != nil {
		t.Fatalf("invalid page: %v", err)
	}
	if page.Type != addonapi.BlockColumn || len(page.Children) < 2 || page.Children[1].ID != "timer_1m" {
		t.Fatalf("no local one-minute touch target: %+v", page)
	}
}

func TestLocalTouchSetsTimerWithoutHomeAssistant(t *testing.T) {
	timer := &recordingTimer{id: "local:sample"}
	reply := HandleLocalTouch(context.Background(), addonapi.TouchEvent{ID: "timer_1m", On: addonapi.OnPage}, timer)
	if timer.calls != 1 || timer.duration != time.Minute || reply.Status != "timer_set" {
		t.Fatalf("local touch failed: reply=%+v timer=%+v", reply, timer)
	}
}

func TestRunLocalTouchStartsTimer(t *testing.T) {
	timer := &recordingTimer{id: "local:sample"}
	screens := make(chan addonapi.ScreenEvent, 1)
	other := make(chan addonapi.Event)
	screens <- addonapi.ScreenEvent{Event: addonapi.EventTouch, Touch: addonapi.TouchEvent{ID: "timer_5m", On: addonapi.OnPage}}
	close(screens)
	close(other)
	if err := RunLocal(context.Background(), other, screens, timer); err != nil || timer.calls != 1 || timer.duration != 5*time.Minute {
		t.Fatalf("local event failed: err=%v timer=%+v", err, timer)
	}
	if got := timer.scenes[0].Children[len(timer.scenes[0].Children)-1].Text; got != "Timer set for 5 minutes." {
		t.Fatalf("success feedback = %q", got)
	}
}

func TestLocalTimerFailureShowsVisibleFeedback(t *testing.T) {
	timer := &recordingTimer{err: errors.New("socket unavailable")}
	screens := make(chan addonapi.ScreenEvent, 1)
	screens <- addonapi.ScreenEvent{Event: addonapi.EventTouch, Touch: addonapi.TouchEvent{ID: "timer_1m", On: addonapi.OnPage}}
	close(screens)
	if err := RunLocal(context.Background(), nil, screens, timer); err != nil {
		t.Fatalf("transient timer failure stopped event loop: %v", err)
	}
	if len(timer.scenes) != 1 || timer.scenes[0].Children[len(timer.scenes[0].Children)-1].Text != "Timer unavailable." {
		t.Fatalf("timer failure feedback missing: %+v", timer.scenes)
	}
}

func TestRunLocalContinuesAfterTransientTimerFailure(t *testing.T) {
	timer := &recordingTimer{
		id:   "local:retry",
		errs: []error{errors.New("temporary timer failure"), nil},
	}
	screens := make(chan addonapi.ScreenEvent, 2)
	screens <- addonapi.ScreenEvent{Event: addonapi.EventTouch, Touch: addonapi.TouchEvent{ID: "timer_1m", On: addonapi.OnPage}}
	screens <- addonapi.ScreenEvent{Event: addonapi.EventTouch, Touch: addonapi.TouchEvent{ID: "timer_5m", On: addonapi.OnPage}}
	close(screens)

	if err := RunLocal(context.Background(), nil, screens, timer); err != nil {
		t.Fatalf("transient timer failure stopped event loop: %v", err)
	}
	if timer.calls != 2 {
		t.Fatalf("timer.start calls = %d, want 2", timer.calls)
	}
	if len(timer.scenes) != 2 {
		t.Fatalf("feedback scene count = %d, want 2", len(timer.scenes))
	}
	if got := timer.scenes[0].Children[len(timer.scenes[0].Children)-1].Text; got != "Timer unavailable." {
		t.Fatalf("failure feedback = %q", got)
	}
	if got := timer.scenes[1].Children[len(timer.scenes[1].Children)-1].Text; got != "Timer set for 5 minutes." {
		t.Fatalf("success feedback = %q", got)
	}
}

func TestRunLocalReturnsFatalScreenTransportError(t *testing.T) {
	transportErr := errors.New("screen transport closed")
	timer := &recordingTimer{id: "local:transport", sceneErr: transportErr}
	screens := make(chan addonapi.ScreenEvent, 1)
	screens <- addonapi.ScreenEvent{Event: addonapi.EventTouch, Touch: addonapi.TouchEvent{ID: "timer_1m", On: addonapi.OnPage}}
	close(screens)

	if err := RunLocal(context.Background(), nil, screens, timer); !errors.Is(err, transportErr) {
		t.Fatalf("screen transport error = %v, want %v", err, transportErr)
	}
}

func TestInvalidTouchShowsVisibleFeedback(t *testing.T) {
	timer := &recordingTimer{id: "local:unused"}
	screens := make(chan addonapi.ScreenEvent, 1)
	screens <- addonapi.ScreenEvent{Event: addonapi.EventTouch, Touch: addonapi.TouchEvent{ID: "not-a-button", On: addonapi.OnPage}}
	close(screens)
	if err := RunLocal(context.Background(), nil, screens, timer); err != nil {
		t.Fatalf("invalid touch stopped the loop: %v", err)
	}
	if timer.calls != 0 || len(timer.scenes) != 1 || timer.scenes[0].Children[len(timer.scenes[0].Children)-1].Text != "Invalid timer command." {
		t.Fatalf("invalid touch feedback or timer call wrong: timer=%+v", timer)
	}
}

func TestOtherTouchDoesNotSetTimer(t *testing.T) {
	timer := &recordingTimer{id: "local:unused"}
	reply := HandleLocalTouch(context.Background(), addonapi.TouchEvent{ID: "timer_1m", On: addonapi.OnCard}, timer)
	if timer.calls != 0 || reply.Status != "invalid_command" {
		t.Fatalf("untrusted touch started timer: reply=%+v timer=%+v", reply, timer)
	}
}
