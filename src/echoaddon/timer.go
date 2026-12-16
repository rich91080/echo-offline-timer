// Package echoaddon routes explicit text timer requests to TECHO5's local timer API.
package echoaddon

import (
	"context"
	"regexp"
	"strconv"
	"time"
)

// TimerStarter is satisfied by the release-tagged TECHO5 addonapi.Client.
type TimerStarter interface {
	StartTimer(context.Context, string, time.Duration) (string, error)
}

// Reply describes a local-only command result; no model or network fallback exists.
type Reply struct {
	Status  string
	Text    string
	TimerID string
}

var timerCommand = regexp.MustCompile(`^set a timer for ([0-9]+) (seconds?|minutes?)$`)

// HandleTimerCommand validates before requesting any device timer write.
func HandleTimerCommand(ctx context.Context, command string, timers TimerStarter) Reply {
	invalid := Reply{Status: "invalid_command", Text: "Invalid timer command."}
	if len(command) > 128 {
		return invalid
	}
	parts := timerCommand.FindStringSubmatch(command)
	if parts == nil {
		return invalid
	}
	n, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || n < 1 {
		return invalid
	}
	seconds := n
	unit := "second"
	if parts[2] == "minute" || parts[2] == "minutes" {
		if n > 1440 {
			return invalid
		}
		seconds = n * 60
		unit = "minute"
	}
	if seconds > 86400 {
		return invalid
	}
	if timers == nil {
		return Reply{Status: "timer_error", Text: "Timer unavailable."}
	}
	id, err := timers.StartTimer(ctx, "Echo", time.Duration(seconds)*time.Second)
	if err != nil || id == "" {
		return Reply{Status: "timer_error", Text: "Timer unavailable."}
	}
	plural := "s"
	if n == 1 {
		plural = ""
	}
	return Reply{Status: "timer_set", Text: "Timer set for " + strconv.FormatInt(n, 10) + " " + unit + plural + ".", TimerID: id}
}
