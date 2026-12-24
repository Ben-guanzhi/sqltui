package popup

import (
	"testing"

	"github.com/LinPr/sqltui/internal/ui"
)

func TestRegisterIsIdempotentAndKeepsCommandsUnique(t *testing.T) {
	Register()
	Register()

	seen := make(map[string]bool, len(Commands))
	for _, c := range Commands {
		if seen[c.Name] {
			t.Errorf("duplicate command name %q in Commands", c.Name)
		}
		seen[c.Name] = true
	}

	f, ok := ui.Factories["help"]
	if !ok || f == nil {
		t.Fatal("help factory is not registered")
	}
	ov, err := f(nil, "")
	if err != nil {
		t.Fatalf("help factory returned error: %v", err)
	}
	if _, isKeyHelp := ov.(*keyHelp); !isKeyHelp {
		t.Errorf("help factory returned %T, want *keyHelp (keyhelp's registration must win)", ov)
	}
}
