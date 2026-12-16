package echoaddon

import (
	"context"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// LocalTimerPage is opened by the owner from TECHO5's on-device Add-ons drawer.
func LocalTimerPage() addonapi.Block {
	return timerPage("")
}

func timerPage(feedback string) addonapi.Block {
	return facePage(addonapi.VoiceIdle, feedback)
}

// HandleLocalTouch accepts only named page targets provided by TECHO5, not arbitrary text.
func HandleLocalTouch(ctx context.Context, touch addonapi.TouchEvent, timers TimerStarter) Reply {
	if touch.On != addonapi.OnPage {
		return Reply{Status: "invalid_command", Text: "Invalid timer command."}
	}
	switch touch.ID {
	case "timer_1m":
		return HandleTimerCommand(ctx, "set a timer for 1 minute", timers)
	case "timer_5m":
		return HandleTimerCommand(ctx, "set a timer for 5 minutes", timers)
	default:
		return Reply{Status: "invalid_command", Text: "Invalid timer command."}
	}
}
