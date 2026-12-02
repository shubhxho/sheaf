package ui

import (
	"os"

	"github.com/atotto/clipboard"
	osc52 "github.com/aymanbagabas/go-osc52/v2"
)

// copyToClipboard tries the system clipboard and also emits an OSC 52
// sequence, which works over SSH and in most modern terminals.
func copyToClipboard(s string) error {
	sysErr := clipboard.WriteAll(s)
	seq := osc52.New(s)
	if os.Getenv("TMUX") != "" && os.Getenv("SHEAF_OSC52_PASSTHROUGH") != "" {
		seq = seq.Tmux()
	}
	_, err := seq.WriteTo(os.Stderr)
	if err != nil && sysErr != nil {
		return sysErr
	}
	return nil
}
