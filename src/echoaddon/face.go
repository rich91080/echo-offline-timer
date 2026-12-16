package echoaddon

import (
	"context"
	"errors"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

const faceRequestTimeout = 5 * time.Second

// FaceRuntime is the daemon-backed surface needed by the integrated face and timer page.
type FaceRuntime interface {
	TimerStarter
	SceneSetter
	FaceStatus(context.Context) (addonapi.FaceStatus, error)
	VoiceStatus(context.Context) (addonapi.VoiceEvent, error)
	Done() <-chan struct{}
	Err() error
}

type faceState struct {
	shown      bool
	unchosen   bool
	voice      string
	feedback   string
}

// RunFace renders the owner-selected face, handles local timer touches, and follows voice phases.
// Transcript fields are intentionally ignored even if a faulty daemon sends them.
func RunFace(ctx context.Context, runtime FaceRuntime, events <-chan addonapi.Event, screen <-chan addonapi.ScreenEvent, voice <-chan addonapi.VoiceEvent) error {
	if runtime == nil {
		return errors.New("face_runtime_unavailable")
	}

	face, err := runtimeFaceStatus(ctx, runtime)
	if err != nil {
		return err
	}
	currentVoice, err := runtimeVoiceStatus(ctx, runtime)
	if err != nil {
		return err
	}

	state := faceState{
		shown:      face.Chosen && face.Shown,
		unchosen:   !face.Chosen,
		voice:      safeVoiceState(currentVoice.State),
	}
	// Publish the drawer page even when the owner has not selected this as
	// their home face; otherwise they cannot use its touch timer controls.
	if err := publishPage(ctx, runtime, state); err != nil {
		return err
	}

	for events != nil || screen != nil || voice != nil {
		// face.state is on the general event stream while voice and screen have
		// dedicated channels. Drain it first so preemption wins over a queued phase.
		if events != nil {
			processed := false
		drainEvents:
			for events != nil {
				select {
				case event, ok := <-events:
					processed = true
					if !ok {
						events = nil
						break drainEvents
					}
					if err := handleFaceEvent(ctx, runtime, &state, event); err != nil {
						return err
					}
				default:
					break drainEvents
				}
			}
			if processed {
				continue
			}
		}

		if events == nil && screen == nil && voice == nil {
			return runtimeConnectionError(runtime)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-runtime.Done():
			return runtimeConnectionError(runtime)
		case event, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			if err := handleFaceEvent(ctx, runtime, &state, event); err != nil {
				return err
			}
		case event, ok := <-screen:
			if !ok {
				screen = nil
				continue
			}
			// A routed page touch proves the Add-ons page is open. Opening it may
			// preempt the home face, but must not disable its timer controls.
			if event.Event != addonapi.EventTouch {
				continue
			}
			request, cancel := context.WithTimeout(ctx, faceRequestTimeout)
			result := HandleLocalTouch(request, event.Touch, runtime)
			cancel()
			state.feedback = result.Text
			if err := publishPage(ctx, runtime, state); err != nil {
				return err
			}
		case event, ok := <-voice:
			if !ok {
				voice = nil
				continue
			}
			if err := handleVoiceEvent(ctx, runtime, &state, event); err != nil {
				return err
			}
		}
	}
	return runtimeConnectionError(runtime)
}

func handleFaceEvent(ctx context.Context, runtime FaceRuntime, state *faceState, event addonapi.Event) error {
	if event.Event != addonapi.EventFaceState {
		return nil
	}
	var status addonapi.FaceStatus
	if err := event.Decode(&status); err != nil {
		return err
	}
	if !status.Shown {
		state.shown = false
		state.unchosen = !status.Chosen
		return nil
	}

	// The event only announces a transition. Re-read both authoritative statuses
	// before drawing because face and voice are delivered on separate channels.
	face, err := runtimeFaceStatus(ctx, runtime)
	if err != nil {
		return err
	}
	state.shown = face.Chosen && face.Shown
	state.unchosen = !face.Chosen
	if !state.shown {
		return nil
	}
	currentVoice, err := runtimeVoiceStatus(ctx, runtime)
	if err != nil {
		return err
	}
	state.voice = safeVoiceState(currentVoice.State)
	state.feedback = ""
	return renderFace(ctx, runtime, *state)
}

func handleVoiceEvent(ctx context.Context, runtime FaceRuntime, state *faceState, _ addonapi.VoiceEvent) error {
	face, err := runtimeFaceStatus(ctx, runtime)
	if err != nil {
		return err
	}
	state.shown = face.Chosen && face.Shown
	state.unchosen = !face.Chosen
	if !state.shown && !state.unchosen {
		return nil
	}
	// The event channel and face.state channel are independent. Re-read the
	// authoritative phase before drawing so an older queued event cannot undo a
	// newer reconciliation. Ignore every text field in the event.
	current, err := runtimeVoiceStatus(ctx, runtime)
	if err != nil {
		return err
	}
	next := safeVoiceState(current.State)
	if next == state.voice {
		return nil
	}
	state.voice = next
	return renderFace(ctx, runtime, *state)
}

func renderFace(ctx context.Context, runtime FaceRuntime, state faceState) error {
	if !state.shown && !state.unchosen {
		return nil
	}
	return publishPage(ctx, runtime, state)
}

func publishPage(ctx context.Context, runtime FaceRuntime, state faceState) error {
	request, cancel := context.WithTimeout(ctx, faceRequestTimeout)
	defer cancel()
	return runtime.SetScene(request, addonapi.OnPage, facePage(state.voice, state.feedback))
}

func runtimeFaceStatus(ctx context.Context, runtime FaceRuntime) (addonapi.FaceStatus, error) {
	request, cancel := context.WithTimeout(ctx, faceRequestTimeout)
	defer cancel()
	return runtime.FaceStatus(request)
}

func runtimeVoiceStatus(ctx context.Context, runtime FaceRuntime) (addonapi.VoiceEvent, error) {
	request, cancel := context.WithTimeout(ctx, faceRequestTimeout)
	defer cancel()
	return runtime.VoiceStatus(request)
}

func runtimeConnectionError(runtime FaceRuntime) error {
	if err := runtime.Err(); err != nil {
		return err
	}
	return addonapi.ErrClosed
}

func safeVoiceState(state string) string {
	switch state {
	case addonapi.VoiceListening, addonapi.VoiceThinking, addonapi.VoiceReplying, addonapi.VoiceIdle:
		return state
	default:
		return addonapi.VoiceIdle
	}
}

func voiceLabel(state string) string {
	switch safeVoiceState(state) {
	case addonapi.VoiceListening:
		return "Listening"
	case addonapi.VoiceThinking:
		return "Thinking"
	case addonapi.VoiceReplying:
		return "Replying"
	default:
		return "Ready"
	}
}

func facePage(voiceState, feedback string) addonapi.Block {
	children := []addonapi.Block{
		{Type: addonapi.BlockText, Text: "Echo timers", Size: addonapi.SizeTitle},
		{Type: addonapi.BlockButton, ID: "timer_1m", Label: "1 minute"},
		{Type: addonapi.BlockButton, ID: "timer_5m", Label: "5 minutes"},
		{Type: addonapi.BlockText, ID: "voice_status", Text: voiceLabel(voiceState), Size: addonapi.SizeBody},
	}
	if feedback != "" {
		children = append(children, addonapi.Block{Type: addonapi.BlockText, ID: "status", Text: feedback, Size: addonapi.SizeBody})
	}
	return addonapi.Block{Type: addonapi.BlockColumn, Spacing: "normal", Children: children}
}
