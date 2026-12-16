package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
	"projectecho/echoaddon"
)

func has(capabilities []string, name string) bool {
	for _, capability := range capabilities {
		if capability == name {
			return true
		}
	}
	return false
}

func run(ctx context.Context, socket string) error {
	if socket == "" {
		return errors.New("missing_addon_socket")
	}
	dialCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	client, err := addonapi.Dial(dialCtx, socket)
	cancel()
	if err != nil {
		return err
	}
	defer client.Close()
	caps := client.Welcome().Capabilities
	for _, required := range []string{
		addonapi.CapScreen,
		addonapi.CapTimers,
		addonapi.CapScreenFace,
		addonapi.CapVoiceEvents,
	} {
		if !has(caps, required) {
			return errors.New("required_capability_not_granted")
		}
	}

	events := client.Events()
	// Register both routed streams before the first scene. The daemon can deliver
	// a touch or voice phase as soon as scene.set is accepted.
	screen := client.WatchScreen()
	voice := client.WatchVoice()
	return echoaddon.RunFace(ctx, client, events, screen, voice)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Getenv(addonapi.EnvSocket)); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "Offline timer add-on unavailable.")
		os.Exit(1)
	}
}
