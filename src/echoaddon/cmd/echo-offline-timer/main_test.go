package main

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

func TestManifestRequiresLocalScreenNotHomeAssistantCommands(t *testing.T) {
	data, err := os.ReadFile("../../addon.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Capabilities []string `json:"capabilities"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if !has(manifest.Capabilities, "screen") || !has(manifest.Capabilities, "timers") || has(manifest.Capabilities, "commands") {
		t.Fatalf("manifest depends on HA commands rather than local touch: %v", manifest.Capabilities)
	}
}

func TestNoSocketCannotStart(t *testing.T) {
	if err := run(context.Background(), ""); err == nil {
		t.Fatal("add-on started without its daemon-issued socket")
	}
}

type protocolDaemon struct {
	listener net.Listener
	path     string
	done     chan error
	scenes   []addonapi.SceneSet
	timer    addonapi.TimerStart
}

func newProtocolDaemon(t *testing.T) *protocolDaemon {
	t.Helper()
	path := filepath.Join(t.TempDir(), "addon.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	d := &protocolDaemon{listener: listener, path: path, done: make(chan error, 1)}
	t.Cleanup(func() { _ = listener.Close() })
	go func() { d.done <- d.serve() }()
	return d
}

func (d *protocolDaemon) send(conn net.Conn, value any) error {
	b, err := addonapi.Marshal(value)
	if err != nil {
		return err
	}
	return addonapi.WriteFrame(conn, b)
}

func (d *protocolDaemon) reply(conn net.Conn, request addonapi.Request, result any) error {
	b, err := addonapi.Marshal(result)
	if err != nil {
		return err
	}
	return d.send(conn, addonapi.Response{ID: request.ID, OK: true, Result: b})
}

func (d *protocolDaemon) serve() error {
	conn, err := d.listener.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()
	for {
		body, _, err := addonapi.ReadFrame(conn, addonapi.MaxMessage)
		if err != nil {
			return err
		}
		var request addonapi.Request
		if err := addonapi.Unmarshal(body, &request); err != nil {
			return err
		}
		switch request.Op {
		case addonapi.OpHello:
			if err := d.reply(conn, request, addonapi.Welcome{API: 1, Addon: "echo-offline-timer", Capabilities: []string{addonapi.CapScreen, addonapi.CapScreenFace, addonapi.CapTimers, addonapi.CapVoiceEvents}}); err != nil {
				return err
			}
		case addonapi.OpFaceStatus:
			if err := d.reply(conn, request, addonapi.FaceStatus{Chosen: true, Shown: true, Reason: addonapi.FaceReasonShown}); err != nil {
				return err
			}
		case addonapi.OpVoiceStatus:
			if err := d.reply(conn, request, addonapi.VoiceEvent{State: addonapi.VoiceIdle}); err != nil {
				return err
			}
		case addonapi.OpSceneSet:
			var scene addonapi.SceneSet
			if err := addonapi.Unmarshal(request.Args, &scene); err != nil {
				return err
			}
			d.scenes = append(d.scenes, scene)
			if len(d.scenes) == 1 {
				if err := d.send(conn, addonapi.Event{Event: "daemon.note", Data: json.RawMessage(`{"text":"drain me"}`)}); err != nil {
					return err
				}
				touch, err := addonapi.Marshal(addonapi.TouchEvent{ID: "timer_1m", On: addonapi.OnPage})
				if err != nil {
					return err
				}
				if err := d.send(conn, addonapi.Event{Event: addonapi.EventTouch, Data: touch}); err != nil {
					return err
				}
			}
			if err := d.reply(conn, request, nil); err != nil {
				return err
			}
			if len(d.scenes) == 2 {
				if err := d.send(conn, addonapi.Event{Event: "daemon.note", Data: json.RawMessage(`{"text":"drain before exit"}`)}); err != nil {
					return err
				}
				return nil
			}
		case addonapi.OpTimerStart:
			if err := addonapi.Unmarshal(request.Args, &d.timer); err != nil {
				return err
			}
			if err := d.reply(conn, request, addonapi.TimerRef{ID: "local:fake1"}); err != nil {
				return err
			}
		default:
			if err := d.reply(conn, request, nil); err != nil {
				return err
			}
		}
	}
}

func TestRunExercisesProtocolAndShowsTouchResult(t *testing.T) {
	d := newProtocolDaemon(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := run(ctx, d.path); err == nil {
		t.Fatal("daemon loss was reported as clean success")
	}
	if ctx.Err() != nil {
		t.Fatalf("daemon loss waited for context expiry: %v", ctx.Err())
	}
	if err := <-d.done; err != nil {
		t.Fatalf("fake daemon: %v", err)
	}
	if len(d.scenes) != 2 {
		t.Fatalf("scene.set count = %d, want initial and feedback page", len(d.scenes))
	}
	if d.timer.Name != "Echo" || d.timer.Seconds != 60 {
		t.Fatalf("timer.start = %+v", d.timer)
	}
	var texts []string
	var collect func(addonapi.Block)
	collect = func(block addonapi.Block) {
		if block.Type == addonapi.BlockText {
			texts = append(texts, block.Text)
		}
		for _, child := range block.Children {
			collect(child)
		}
		for _, slot := range block.Slots {
			collect(slot.Block)
		}
	}
	collect(d.scenes[1].Scene)
	if !strings.Contains(strings.Join(texts, "\n"), "Timer set for 1 minute.") {
		t.Fatalf("feedback page texts = %v", texts)
	}
}
