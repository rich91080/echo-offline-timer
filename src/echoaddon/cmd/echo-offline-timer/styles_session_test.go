package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

type pickerStep struct {
	image string
	touch string
}

func TestFacePickerWireSessionAndRestart(t *testing.T) {
	t.Setenv("TECHO5_ADDON_STATE", t.TempDir())
	// Drive only advertised controls, one touch per acknowledged scene, through
	// the actual framed daemon API. End this connection on Original.
	pickerWireSession(t, []pickerStep{
		{"face_bg", "face_picker"}, {"face_bg", "face_pixelated"},
		{"pixelated_awake", "face_picker"}, {"pixelated_awake", "face_smooth"},
		{"smooth_awake", "face_picker"}, {"smooth_awake", "face_original"},
		{"face_bg", ""},
	}, 6)
	pickerWireSession(t, []pickerStep{{"face_bg", ""}}, 2)
	// Persist then reload a non-default choice as well. Reloading Original alone
	// could pass even if the add-on discarded the saved choice on every restart.
	pickerWireSession(t, []pickerStep{
		{"face_bg", "face_picker"}, {"face_bg", "face_smooth"},
		{"smooth_awake", "face_picker"}, {"smooth_awake", "face_cancel"}, {"smooth_awake", ""},
	}, 4)
	pickerWireSession(t, []pickerStep{{"smooth_awake", ""}}, 2)
}

func pickerWireSession(t *testing.T, steps []pickerStep, wantImages int) {
	t.Helper()
	path := fmt.Sprintf("echo-picker-%d-%d.sock", os.Getpid(), time.Now().UnixNano())
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	defer listener.Close()
	done := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
		done <- servePickerWire(conn, steps, wantImages)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	runErr := run(ctx, path)
	_ = listener.Close()
	if err := <-done; err != nil {
		t.Fatalf("picker wire: %v", err)
	}
	if runErr == nil || ctx.Err() != nil {
		t.Fatalf("expected daemon disconnect, got %v (%v)", runErr, ctx.Err())
	}
}

func servePickerWire(conn net.Conn, steps []pickerStep, wantImages int) error {
	d := combinedDaemon{}
	images := make(map[string][]byte)
	n := 0
	for {
		body, _, err := addonapi.ReadFrame(conn, addonapi.MaxMessage)
		if err != nil {
			return err
		}
		var req addonapi.Request
		if err := addonapi.Unmarshal(body, &req); err != nil {
			return err
		}
		switch req.Op {
		case addonapi.OpHello:
			err = d.reply(conn, req, addonapi.Welcome{API: addonapi.Version, Addon: "echo-offline-timer", Capabilities: []string{addonapi.CapScreen, addonapi.CapTimers, addonapi.CapScreenFace, addonapi.CapVoiceEvents}})
		case addonapi.OpFaceStatus:
			// A user opening the Add-ons drawer preempts the selected home face.
			shown := n == 0
			status := addonapi.FaceStatus{Chosen: true, Shown: shown, Reason: addonapi.FaceReasonPreempted}
			if shown {
				status.Reason = addonapi.FaceReasonShown
			}
			err = d.reply(conn, req, status)
		case addonapi.OpVoiceStatus:
			err = d.reply(conn, req, addonapi.VoiceEvent{State: addonapi.VoiceIdle})
		case addonapi.OpImagePut:
			var image addonapi.ImagePut
			if err := addonapi.Unmarshal(req.Args, &image); err != nil {
				return err
			}
			if _, duplicate := images[image.Name]; duplicate {
				return fmt.Errorf("duplicate image upload: %s", image.Name)
			}
			images[image.Name] = image.Data
			err = d.reply(conn, req, addonapi.ImageBudget{Budget: addonapi.MaxImageBudget})
		case addonapi.OpSceneSet:
			var scene addonapi.SceneSet
			if err := addonapi.Unmarshal(req.Args, &scene); err != nil {
				return err
			}
			step := steps[n]
			if scene.On != addonapi.OnPage || scene.Scene.Image != step.image {
				return fmt.Errorf("step %d: target %s image %s, expected page %s", n, scene.On, scene.Scene.Image, step.image)
			}
			pickerOpen := step.touch != "" && step.touch != "face_picker"
			for _, id := range []string{"timer_1m", "timer_5m"} {
				if hasButton(scene, id) == pickerOpen {
					return fmt.Errorf("step %d: %s visibility incorrect (picker open: %t)", n, id, pickerOpen)
				}
			}
			if hasButton(scene, "face_cancel") != pickerOpen {
				return fmt.Errorf("step %d: Cancel visibility incorrect", n)
			}
			look, err := addonapi.Marshal(scene.Scene)
			if err != nil {
				return err
			}
			if err := addonapi.ValidLook(look, images, addonapi.LookOptions{Width: 960, Height: 480, Face: true}); err != nil {
				return fmt.Errorf("step %d canvas: %w", n, err)
			}
			if err := d.reply(conn, req, nil); err != nil {
				return err
			}
			n++
			if n == len(steps) {
				if len(images) != wantImages {
					return fmt.Errorf("uploaded %d images, want %d", len(images), wantImages)
				}
				return nil
			}
			if n == 1 {
				if err := d.event(conn, addonapi.EventFaceState, addonapi.FaceStatus{Chosen: true, Shown: false, Reason: addonapi.FaceReasonPreempted}); err != nil {
					return err
				}
			}
			if !hasButton(scene, step.touch) {
				return fmt.Errorf("step %d: %s is not a visible button (%s)", n, step.touch, strings.TrimSpace(sceneWords(scene)))
			}
			if pickerOpen {
				// Already routed on the preceding scene, but delivered while the picker owns the screen.
				for _, id := range []string{"timer_1m", "timer_5m"} {
					if err := d.event(conn, addonapi.EventTouch, addonapi.TouchEvent{On: addonapi.OnPage, ID: id}); err != nil {
						return err
					}
				}
			}
			err = d.event(conn, addonapi.EventTouch, addonapi.TouchEvent{On: addonapi.OnPage, ID: step.touch})
		default:
			return fmt.Errorf("unexpected operation %q during picker (no timer start allowed)", req.Op)
		}
		if err != nil {
			return err
		}
	}
}
