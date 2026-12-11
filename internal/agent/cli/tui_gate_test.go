package cli

import (
	"bytes"
	"strings"
	"testing"
)

// Desktop-only distribution (plan/13): bare `trqsh` must print the migration
// message and exit cleanly instead of opening the TUI, while `daemon` (the
// desktop sidecar) and TRQSH_ENABLE_TUI=1 keep their old behaviour.
func TestTUIDisabledByDefault(t *testing.T) {
	t.Setenv("TRQSH_ENABLE_TUI", "")

	root := newRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs(nil) // bare `trqsh`
	if err := root.Execute(); err != nil {
		t.Fatalf("bare trqsh should exit cleanly, got: %v", err)
	}
	msg := out.String()
	for _, want := range []string{
		"https://trqsh.uz/download",
		"~/.trqsh",
		"TRQSH_ENABLE_TUI=1",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("disabled message missing %q:\n%s", want, msg)
		}
	}
}

func TestTUIEnabledViaEnvGateCheck(t *testing.T) {
	t.Setenv("TRQSH_ENABLE_TUI", "1")
	if !tuiEnabled() {
		t.Error("TRQSH_ENABLE_TUI=1 should enable the TUI gate")
	}
	// Only called here; actually opening a TUI needs a TTY/daemon and is
	// covered by the existing TUI tests.
}

func TestDaemonCommandStaysRegisteredAndHidden(t *testing.T) {
	root := newRootCmd()
	for _, cmd := range root.Commands() {
		if cmd.Name() == "daemon" {
			if !cmd.Hidden {
				t.Error("daemon must stay hidden from --help (desktop sidecar detail)")
			}
			return
		}
	}
	t.Fatal("daemon subcommand missing — the desktop app spawns it (plan/13)")
}
