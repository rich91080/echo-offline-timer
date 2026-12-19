package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

type combinedDaemon struct {
	listener net.Listener
	path     string
	done     chan error

	scenes []addonapi.SceneSet
	timer  addonapi.TimerStart
	images []addonapi.ImagePut

	capabilities      []string
	faceStatusCalls   int
	voiceStatusCalls  int
	hidden            bool
	preemptSent       bool
	hiddenSceneSets   int
	postFinalScenes   int
	finalSceneSeen    bool
	initialEventsSent bool
}

func newCombinedDaemon(t *testing.T) *combinedDaemon {
	t.Helper()
	path := fmt.Sprintf("echoaddon-%d-%d.sock", os.Getpid(), time.Now().UnixNano())
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	d := &combinedDaemon{
		listener: listener,
		path:     path,
		done:     make(chan error, 1),
		capabilities: []string{
			addonapi.CapScreen,
			addonapi.CapTimers,
			addonapi.CapScreenFace,
			addonapi.CapVoiceEvents,
		},
	}
	t.Cleanup(func() {
		_ = listener.Close()
		_ = os.Remove(path)
	})
	go func() { d.done <- d.serve() }()
	return d
}

func (d *combinedDaemon) send(conn net.Conn, value any) error {
	body, err := addonapi.Marshal(value)
	if err != nil {
		return err
	}
	return addonapi.WriteFrame(conn, body)
}

func (d *combinedDaemon) reply(conn net.Conn, request addonapi.Request, result any) error {
	body, err := addonapi.Marshal(result)
	if err != nil {
		return err
	}
	return d.send(conn, addonapi.Response{ID: request.ID, OK: true, Result: body})
}

func (d *combinedDaemon) event(conn net.Conn, name string, value any) error {
	body, err := addonapi.Marshal(value)
	if err != nil {
		return err
	}
	return d.send(conn, addonapi.Event{Event: name, Data: body})
}

func (d *combinedDaemon) serve() error {
	conn, err := d.listener.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()

	for {
		body, _, err := addonapi.ReadFrame(conn, addonapi.MaxMessage)
		if err != nil {
			var timeout net.Error
			if d.hidden && errors.As(err, &timeout) && timeout.Timeout() {
				d.hidden = false
				if err := d.event(conn, addonapi.EventFaceState, addonapi.FaceStatus{
					Chosen: true, Shown: true, Reason: addonapi.FaceReasonShown,
				}); err != nil {
					return err
				}
				_ = conn.SetReadDeadline(time.Time{})
				continue
			}
			if d.finalSceneSeen && errors.As(err, &timeout) && timeout.Timeout() {
				return nil
			}
			if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		var request addonapi.Request
		if err := addonapi.Unmarshal(body, &request); err != nil {
			return err
		}

		switch request.Op {
		case addonapi.OpHello:
			if err := d.reply(conn, request, addonapi.Welcome{
				API:          addonapi.Version,
				Addon:        "echo-offline-timer",
				Capabilities: d.capabilities,
			}); err != nil {
				return err
			}
		case addonapi.OpFaceStatus:
			d.faceStatusCalls++
			if err := d.reply(conn, request, addonapi.FaceStatus{
				Chosen: true, Shown: true, Reason: addonapi.FaceReasonShown,
			}); err != nil {
				return err
			}
		case addonapi.OpVoiceStatus:
			d.voiceStatusCalls++
			state := addonapi.VoiceIdle
			if d.voiceStatusCalls == 2 {
				state = addonapi.VoiceListening
			} else if d.voiceStatusCalls > 2 {
				state = addonapi.VoiceThinking
			}
			if err := d.reply(conn, request, addonapi.VoiceEvent{State: state}); err != nil {
				return err
			}
			if d.voiceStatusCalls == 4 {
				// This old phase arrives after the authoritative status response.
				if err := d.event(conn, addonapi.EventVoice, addonapi.VoiceEvent{
					State: addonapi.VoiceListening, Heard: "PRIVATE HEARD", Reply: "PRIVATE REPLY",
				}); err != nil {
					return err
				}
			}
		case addonapi.OpImagePut:
			var image addonapi.ImagePut
			if err := addonapi.Unmarshal(request.Args, &image); err != nil {
				return err
			}
			d.images = append(d.images, image)
			if err := d.reply(conn, request, addonapi.ImageBudget{Used: len(image.Data), Budget: addonapi.MaxImageBudget}); err != nil {
				return err
			}
		case addonapi.OpTimerStart:
			if err := addonapi.Unmarshal(request.Args, &d.timer); err != nil {
				return err
			}
			if err := d.reply(conn, request, addonapi.TimerRef{ID: "local:combined"}); err != nil {
				return err
			}
			if err := d.event(conn, addonapi.EventVoice, addonapi.VoiceEvent{
				State: addonapi.VoiceThinking, Heard: "PRIVATE HEARD", Reply: "PRIVATE REPLY",
			}); err != nil {
				return err
			}
		case addonapi.OpSceneSet:
			var scene addonapi.SceneSet
			if err := addonapi.Unmarshal(request.Args, &scene); err != nil {
				return err
			}
			d.scenes = append(d.scenes, scene)
			words := sceneWords(scene)
			if d.hidden {
				d.hiddenSceneSets++
			}
			if d.finalSceneSeen {
				d.postFinalScenes++
			}
			if err := d.reply(conn, request, nil); err != nil {
				return err
			}
			switch {
			case len(d.scenes) == 1:
				// Both watched streams receive input before the initial response.
				d.initialEventsSent = true
				if err := d.event(conn, addonapi.EventVoice, addonapi.VoiceEvent{
					State: addonapi.VoiceListening, Heard: "PRIVATE HEARD", Reply: "PRIVATE REPLY",
				}); err != nil {
					return err
				}
				touch, err := addonapi.Marshal(addonapi.TouchEvent{ID: "timer_1m", On: addonapi.OnPage})
				if err != nil {
					return err
				}
				if err := d.send(conn, addonapi.Event{Event: addonapi.EventTouch, Data: touch}); err != nil {
					return err
				}
			case strings.Contains(words, "Thinking") && !d.preemptSent:
				d.preemptSent = true
				d.hidden = true
				if err := d.event(conn, addonapi.EventFaceState, addonapi.FaceStatus{
					Chosen: true, Shown: false, Reason: addonapi.FaceReasonPreempted,
				}); err != nil {
					return err
				}
				// This old phase must not draw while the face is preempted.
				if err := d.event(conn, addonapi.EventVoice, addonapi.VoiceEvent{
					State: addonapi.VoiceListening, Heard: "PRIVATE HEARD", Reply: "PRIVATE REPLY",
				}); err != nil {
					return err
				}
				_ = conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
			case strings.Contains(words, "Thinking") && d.preemptSent && !d.finalSceneSeen && !d.hidden:
				// The re-shown authoritative Thinking scene is the final expected scene.
				d.finalSceneSeen = true
				_ = conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
			case d.hidden && !d.finalSceneSeen:
				// No-op: any unexpected scene while hidden was recorded above.
			}
		}
	}
}

func sceneWords(scene addonapi.SceneSet) string {
	var words []string
	var walk func(addonapi.Block)
	walk = func(block addonapi.Block) {
		if block.Text != "" {
			words = append(words, block.Text)
		}
		for _, child := range block.Children {
			walk(child)
		}
		for _, slot := range block.Slots {
			walk(slot.Block)
		}
	}
	walk(scene.Scene)
	return strings.Join(words, " ")
}

func hasButton(scene addonapi.SceneSet, id string) bool {
	var found func(addonapi.Block) bool
	found = func(block addonapi.Block) bool {
		if block.Type == addonapi.BlockButton && block.ID == id {
			return true
		}
		for _, child := range block.Children {
			if found(child) {
				return true
			}
		}
		for _, slot := range block.Slots {
			if found(slot.Block) {
				return true
			}
		}
		return false
	}
	return found(scene.Scene)
}

func TestCombinedFaceTimerVoiceFlowUsesOnlyPhaseAndSurvivesPreemption(t *testing.T) {
	d := newCombinedDaemon(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	runErr := run(ctx, d.path)
	daemonErr := <-d.done
	if daemonErr != nil {
		t.Fatalf("fake daemon: %v", daemonErr)
	}
	if runErr == nil {
		t.Fatal("daemon loss was reported as clean success")
	}
	if ctx.Err() != nil {
		t.Fatalf("daemon loss waited for context expiry: run=%v context=%v", runErr, ctx.Err())
	}
	if d.capabilities == nil {
		t.Fatal("fake daemon did not define capabilities")
	}
	if len(d.images) != 2 || d.images[0].Name == "" || len(d.images[0].Data) == 0 || d.images[1].Name == "" || len(d.images[1].Data) == 0 {
		t.Fatalf("face image uploads = %d, want one open and one closed image.put", len(d.images))
	}
	if d.images[0].Name != "face_bg" || d.images[1].Name != "face_eyes_closed" {
		t.Fatalf("face image upload names = %q, %q", d.images[0].Name, d.images[1].Name)
	}
	if d.scenes[0].Scene.Type != addonapi.BlockCanvas || d.scenes[0].Scene.Image != d.images[0].Name {
		t.Fatalf("initial face scene = %+v, image.put = %q", d.scenes[0].Scene, d.images[0].Name)
	}
	if !d.initialEventsSent {
		t.Fatal("fake daemon did not send early touch and voice events")
	}
	if d.faceStatusCalls < 2 || d.voiceStatusCalls < 5 {
		t.Fatalf("status reconciliation calls: face=%d voice=%d", d.faceStatusCalls, d.voiceStatusCalls)
	}
	if d.timer.Name != "Echo" || d.timer.Seconds != 60 {
		t.Fatalf("timer.start = %+v", d.timer)
	}
	if d.hiddenSceneSets != 0 {
		t.Fatalf("scene.set while face was hidden = %d", d.hiddenSceneSets)
	}
	if d.postFinalScenes != 0 {
		t.Fatalf("stale voice phase regressed face after reconciliation: %d extra scenes", d.postFinalScenes)
	}
	if len(d.scenes) < 4 {
		t.Fatalf("scene.set count = %d, want initial, voice, feedback, and reconciled face", len(d.scenes))
	}

	initial := sceneWords(d.scenes[0])
	if !strings.Contains(initial, "Ready") || !hasButton(d.scenes[0], "timer_1m") || !hasButton(d.scenes[0], "timer_5m") {
		t.Fatalf("initial face page lacks Ready and timer buttons: %q", initial)
	}
	var feedbackFound, listeningFound, thinkingFound bool
	for _, scene := range d.scenes {
		words := sceneWords(scene)
		if strings.Contains(words, "Timer set for 1 minute.") {
			feedbackFound = hasButton(scene, "timer_1m") && hasButton(scene, "timer_5m")
		}
		if strings.Contains(words, "Listening") {
			listeningFound = true
		}
		if strings.Contains(words, "Thinking") {
			thinkingFound = true
		}
		if strings.Contains(words, "PRIVATE HEARD") || strings.Contains(words, "PRIVATE REPLY") || strings.Contains(words, "Heard") || strings.Contains(words, "Reply") {
			t.Fatalf("transcript or reply leaked into scene: %q", words)
		}
	}
	if !feedbackFound {
		t.Fatal("timer feedback did not preserve face buttons")
	}
	if !listeningFound || !thinkingFound {
		t.Fatalf("voice phases missing: listening=%v thinking=%v", listeningFound, thinkingFound)
	}
}
