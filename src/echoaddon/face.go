package echoaddon

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

const faceRequestTimeout = 5 * time.Second

var (
	faceBlinkInterval = 10 * time.Second
	faceBlinkDuration = 300 * time.Millisecond
	faceDozeAfter     = 2 * time.Minute
)

// FaceRuntime is the daemon-backed surface needed by the integrated face and timer page.
type FaceRuntime interface {
	TimerStarter
	SceneSetter
	ImagePutter
	FaceStatus(context.Context) (addonapi.FaceStatus, error)
	VoiceStatus(context.Context) (addonapi.VoiceEvent, error)
	Done() <-chan struct{}
	Err() error
}

// ImagePutter is the pinned TECHO5 image.put operation used by the face background.
type ImagePutter interface {
	PutImage(context.Context, string, []byte) (addonapi.ImageBudget, error)
}

type faceState struct {
	shown       bool
	unchosen    bool
	blinkClosed bool
	dozing      bool
	picking     bool
	style       faceStyle
	voice       string
	feedback    string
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

	styleDir := os.Getenv("TECHO5_ADDON_STATE")
	loaded := make(map[faceStyle]bool, 3)
	state := faceState{
		shown:    face.Chosen && face.Shown,
		unchosen: !face.Chosen,
		voice:    safeVoiceState(currentVoice.State),
		style:    readFaceStyle(styleDir),
	}
	if err := ensureStyleImages(ctx, runtime, loaded, state.style); err != nil {
		return err
	}
	// Publish the drawer page even when the owner has not selected this as
	// their home face; otherwise they cannot use its touch timer controls.
	if err := publishPage(ctx, runtime, state); err != nil {
		return err
	}
	var blinkTimer *time.Timer
	var blinkC <-chan time.Time
	var dozeTimer *time.Timer
	var dozeC <-chan time.Time
	stopDoze := func() {
		if dozeTimer != nil {
			dozeTimer.Stop()
		}
		dozeTimer, dozeC = nil, nil
	}
	resetDoze := func() {
		stopDoze()
		if state.shown && !state.picking && !state.dozing && state.voice == addonapi.VoiceIdle {
			dozeTimer = time.NewTimer(faceDozeAfter)
			dozeC = dozeTimer.C
		}
	}
	defer stopDoze()
	stopBlink := func() {
		if blinkTimer == nil {
			return
		}
		if !blinkTimer.Stop() {
			select {
			case <-blinkTimer.C:
			default:
			}
		}
		blinkTimer = nil
		blinkC = nil
	}
	armBlink := func(delay time.Duration) {
		stopBlink()
		blinkTimer = time.NewTimer(delay)
		blinkC = blinkTimer.C
	}
	if state.shown {
		armBlink(faceBlinkInterval)
	}
	defer stopBlink()
	resetDoze()
	onFaceChange := func() {
		if state.shown {
			armBlink(faceBlinkInterval)
		} else {
			stopBlink()
		}
		resetDoze()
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
					if event.Event == addonapi.EventFaceState {
						onFaceChange()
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
		case <-dozeC:
			stopDoze()
			face, err := runtimeFaceStatus(ctx, runtime)
			if err != nil {
				return err
			}
			if !face.Chosen || !face.Shown {
				continue
			}
			voice, err := runtimeVoiceStatus(ctx, runtime)
			if err != nil {
				return err
			}
			if safeVoiceState(voice.State) != addonapi.VoiceIdle {
				continue
			}
			state.dozing = true
			state.blinkClosed = false
			stopBlink()
			if err := renderFaceWithAuthoritativeStatus(ctx, runtime, &state); err != nil {
				return err
			}
		case <-blinkC:
			if state.dozing || state.picking {
				stopBlink()
				continue
			}
			// face.state can lag a real preemption. Never draw an unsolicited
			// blink from cached status while the clock/face is hidden.
			face, err := runtimeFaceStatus(ctx, runtime)
			if err != nil {
				return err
			}
			state.shown = face.Chosen && face.Shown
			state.unchosen = !face.Chosen
			if !state.shown {
				state.blinkClosed = false
				stopBlink()
				continue
			}
			state.blinkClosed = !state.blinkClosed
			if err := renderFace(ctx, runtime, state); err != nil {
				return err
			}
			if state.blinkClosed {
				armBlink(faceBlinkDuration)
			} else {
				armBlink(faceBlinkInterval)
			}
		case event, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			if err := handleFaceEvent(ctx, runtime, &state, event); err != nil {
				return err
			}
			if event.Event == addonapi.EventFaceState {
				onFaceChange()
			}
		case event, ok := <-screen:
			if !ok {
				screen = nil
				continue
			}
			// A routed page touch can come from the drawer even while the home
			// face is preempted. Apply the current picker state before dispatch.
			if event.Event != addonapi.EventTouch {
				continue
			}
			if event.Touch.On != addonapi.OnPage {
				continue
			}
			id := event.Touch.ID
			choice := styleFromTouch(id)
			if state.picking && choice == "" && id != "face_cancel" {
				continue // Includes queued preset taps from the previous scene.
			}
			if !state.picking && (choice != "" || id == "face_cancel") {
				continue
			}
			state.dozing, state.blinkClosed = false, false
			if id == "face_picker" || id == "face_cancel" {
				state.picking = id == "face_picker"
				state.feedback = ""
				onFaceChange()
				if err := publishPage(ctx, runtime, state); err != nil {
					return err
				}
				continue
			}
			if choice != "" {
				if err := ensureStyleImages(ctx, runtime, loaded, choice); err != nil {
					return err
				}
				state.picking = false
				state.feedback = ""
				state.style = choice
				if err := saveFaceStyle(styleDir, choice); err != nil {
					state.feedback = "Style not saved"
				}
				onFaceChange()
				if err := publishPage(ctx, runtime, state); err != nil {
					return err
				}
				continue
			}
			onFaceChange()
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
			previous := state.voice
			if err := handleVoiceEvent(ctx, runtime, &state, event); err != nil {
				return err
			}
			if previous != state.voice {
				onFaceChange()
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
		state.blinkClosed = false
		state.dozing = false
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
		state.blinkClosed = false
		return nil
	}
	currentVoice, err := runtimeVoiceStatus(ctx, runtime)
	if err != nil {
		return err
	}
	state.voice = safeVoiceState(currentVoice.State)
	state.feedback = ""
	state.blinkClosed = false
	state.dozing, state.picking = false, false
	return renderFaceWithAuthoritativeStatus(ctx, runtime, state)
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
	state.dozing, state.blinkClosed = false, false
	return renderFaceWithAuthoritativeStatus(ctx, runtime, state)
}

func renderFaceWithAuthoritativeStatus(ctx context.Context, runtime FaceRuntime, state *faceState) error {
	face, err := runtimeFaceStatus(ctx, runtime)
	if err != nil {
		return err
	}
	state.shown = face.Chosen && face.Shown
	state.unchosen = !face.Chosen
	if !state.shown {
		state.blinkClosed = false
		state.dozing = false
	}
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
	return runtime.SetScene(request, addonapi.OnPage, faceScene(state))
}

func faceScene(state faceState) addonapi.Block {
	page := facePageWithImage(faceImageForState(state), state.voice, state.feedback)
	var slots []addonapi.Slot
	for _, slot := range page.Slots {
		if slot.ID == "timer_1m" || slot.ID == "timer_5m" {
			if state.picking {
				continue
			}
			if state.style == pixelatedStyle || state.style == smoothStyle {
				// Leave the center clear of the low smile even when the drawer
				// cover-crops the canvas and grows the timer touch targets.
				slot.Box[0] = .21
				if slot.ID == "timer_5m" {
					slot.Box[0] = .61
				}
				slot.Box[1] = .86
			}
		}
		if slot.ID == "voice_status" && state.dozing && state.voice == addonapi.VoiceIdle {
			slot.Block.Text = "Dozing"
		}
		slots = append(slots, slot)
	}
	page.Slots = append(slots, pickerSlots(state)...)
	return page
}

func putImage(ctx context.Context, runtime FaceRuntime, name string, image []byte) error {
	request, cancel := context.WithTimeout(ctx, faceRequestTimeout)
	defer cancel()
	_, err := runtime.PutImage(request, name, image)
	return err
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
	return facePageWithImage(faceImageName, voiceState, feedback)
}

func facePageWithImage(imageName, voiceState, feedback string) addonapi.Block {
	slots := []addonapi.Slot{
		addonapi.CanvasSlot("timer_1m", 0.29, 0.78, 0.18, 0.12, addonapi.Button("timer_1m", "1 minute", "mdi:timer")),
		addonapi.CanvasSlot("timer_5m", 0.53, 0.78, 0.18, 0.12, addonapi.Button("timer_5m", "5 minutes", "mdi:timer")),
		addonapi.CanvasSlot("voice_status", 0.39, 0.61, 0.22, 0.08, addonapi.Block{Type: addonapi.BlockText, ID: "voice_status", Text: voiceLabel(voiceState), Size: addonapi.SizeBody, Align: "center"}, "#7be7fa"),
	}
	if feedback != "" {
		slots = append(slots, addonapi.CanvasSlot("status", 0.32, 0.69, 0.36, 0.06, addonapi.Block{Type: addonapi.BlockText, ID: "status", Text: feedback, Size: addonapi.SizeSmall, Align: "center"}, "#a4becb"))
	}
	page := addonapi.Canvas(imageName, "inter", slots...)
	page.ID = "face_canvas"
	return page
}

func faceImageForState(state faceState) string {
	awake, closed, _, _ := styleFrames(state.style)
	if state.blinkClosed || state.dozing {
		return closed
	}
	return awake
}
