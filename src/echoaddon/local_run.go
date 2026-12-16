package echoaddon

import (
	"context"
	"errors"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// SceneSetter is the screen part of the TECHO5 client used to refresh the page with feedback.
type SceneSetter interface {
	SetScene(context.Context, string, addonapi.Block) error
}

// RunLocal receives only TECHO5's on-device screen taps; other daemon events are drained.
func RunLocal(ctx context.Context, events <-chan addonapi.Event, screen <-chan addonapi.ScreenEvent, timers TimerStarter) error {
	setter, _ := timers.(SceneSetter)
	for events != nil || screen != nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case _, ok := <-events:
			if !ok {
				events = nil
			}
		case ev, ok := <-screen:
			if !ok {
				screen = nil
				continue
			}
			if ev.Event != addonapi.EventTouch {
				continue
			}
			request, cancel := context.WithTimeout(ctx, 5*time.Second)
			result := HandleLocalTouch(request, ev.Touch, timers)
			cancel()
			if setter == nil {
				return errors.New("screen_unavailable")
			}
			feedback, feedbackCancel := context.WithTimeout(ctx, 5*time.Second)
			feedbackErr := setter.SetScene(feedback, addonapi.OnPage, timerPage(result.Text))
			feedbackCancel()
			if feedbackErr != nil {
				return feedbackErr
			}
		}
	}
	return nil
}
