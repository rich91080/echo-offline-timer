package echoaddon

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

type recordingTimer struct {
	calls    int
	name     string
	duration time.Duration
	id       string
	err      error
	errs     []error
	sceneErr error
	scenes   []addonapi.Block
}

func (r *recordingTimer) StartTimer(_ context.Context, name string, duration time.Duration) (string, error) {
	r.calls++
	r.name, r.duration = name, duration
	if len(r.errs) > 0 {
		err := r.errs[0]
		r.errs = r.errs[1:]
		return r.id, err
	}
	return r.id, r.err
}

func (r *recordingTimer) SetScene(_ context.Context, on string, scene addonapi.Block) error {
	if r.sceneErr != nil {
		return r.sceneErr
	}
	if on != addonapi.OnPage {
		return errors.New("unexpected scene target")
	}
	r.scenes = append(r.scenes, scene)
	return nil
}

func TestMissingTimerClientFailsClosed(t *testing.T) {
	reply := HandleTimerCommand(context.Background(), "set a timer for 1 second", nil)
	if reply.Status != "timer_error" || reply.TimerID != "" {
		t.Fatalf("unexpected reply: %+v", reply)
	}
}

func TestInvalidCommandsNeverRequestTimer(t *testing.T) {
	for _, command := range []string{
		"set a timer for 0 seconds", "set a timer for 86401 seconds",
		"set a timer for 1441 minutes", "set a timer for -1 seconds",
		"set a timer for 999999999999999999999 seconds", "turn on wifi",
	} {
		timer := &recordingTimer{id: "local:unused"}
		reply := HandleTimerCommand(context.Background(), command, timer)
		if timer.calls != 0 || reply.Status != "invalid_command" || reply.TimerID != "" {
			t.Fatalf("invalid %q requested timer or wrong reply: %+v %+v", command, timer, reply)
		}
	}
}

func TestSetTimerMinutesUsesDeviceTimer(t *testing.T) {
	timer := &recordingTimer{id: "local:sample"}
	reply := HandleTimerCommand(context.Background(), "set a timer for 2 minutes", timer)
	if timer.calls != 1 || timer.name != "Echo" || timer.duration != 2*time.Minute {
		t.Fatalf("wrong device call: %+v", timer)
	}
	if reply.Status != "timer_set" || reply.Text != "Timer set for 2 minutes." || reply.TimerID != "local:sample" {
		t.Fatalf("wrong reply: %+v", reply)
	}
}
