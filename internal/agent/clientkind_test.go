package agent

import "testing"

// ClientKind resolution (plan/13 Phase 3): desktop sets TRQSH_CLIENT_KIND when
// spawning its bundled agent; everything else reports "cli".
func TestClientKindResolution(t *testing.T) {
	t.Setenv("TRQSH_CLIENT_KIND", "")
	if got := ClientKind(); got != ClientKindCLI {
		t.Errorf("unset env: got %q, want %q", got, ClientKindCLI)
	}
	t.Setenv("TRQSH_CLIENT_KIND", "desktop")
	if got := ClientKind(); got != ClientKindDesktop {
		t.Errorf("desktop env: got %q, want %q", got, ClientKindDesktop)
	}
	t.Setenv("TRQSH_CLIENT_KIND", " Desktop ")
	if got := ClientKind(); got != ClientKindDesktop {
		t.Errorf("padded/mixed env: got %q, want %q", got, ClientKindDesktop)
	}
}
