package hook

import (
	"encoding/json/v2"
	"maps"
	"os"
	"reflect"
	"slices"
	"testing"
)

// hooksFile is the part of a plugin's hooks/hooks.json this program uses.
type hooksFile struct {
	Hooks map[string][]struct {
		Matcher *string `json:"matcher"`
		Hooks   []struct {
			Type    string   `json:"type"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"hooks"`
	} `json:"hooks"`
}

func readHooks(t *testing.T, path string) hooksFile {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f hooksFile
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return f
}

// handled lists the events Decode knows, sorted.
func handled() []string {
	return slices.Sorted(maps.Keys(decoders))
}

// TestPluginHooks checks that hooks.json registers exactly the events the
// program decodes, each with one command that runs the launcher with the
// role hook. Claude Code accepts a file with an unknown event name and then
// drops that entry in silence, so a typo would otherwise go unnoticed.
func TestPluginHooks(t *testing.T) {
	f := readHooks(t, "../../hooks/hooks.json")
	if got := slices.Sorted(maps.Keys(f.Hooks)); !slices.Equal(got, handled()) {
		t.Fatalf("hooks.json registers %q, want %q", got, handled())
	}
	for event, groups := range f.Hooks {
		if len(groups) != 1 {
			t.Errorf("%s: %d matcher groups, want 1", event, len(groups))
			continue
		}
		g := groups[0]
		if g.Matcher != nil {
			t.Errorf("%s: matcher %q, want none, so every tool and source reaches the program", event, *g.Matcher)
		}
		if len(g.Hooks) != 1 {
			t.Errorf("%s: %d hooks, want 1", event, len(g.Hooks))
			continue
		}
		h := g.Hooks[0]
		if h.Type != "command" || h.Command != "${CLAUDE_PLUGIN_ROOT}/bin/continual-learning" || !slices.Equal(h.Args, []string{"hook"}) {
			t.Errorf("%s: hook %+v, want the command ${CLAUDE_PLUGIN_ROOT}/bin/continual-learning with the argument hook", event, h)
		}
	}
}

// TestRecorderHooks checks that the recording plugin saves every event the
// program handles, so each can have a recorded payload.
func TestRecorderHooks(t *testing.T) {
	f := readHooks(t, "../../e2e/testdata/recorder/hooks/hooks.json")
	if got := slices.Sorted(maps.Keys(f.Hooks)); !slices.Equal(got, handled()) {
		t.Errorf("the recorder registers %q, want %q", got, handled())
	}
	var recorded []string
	for _, p := range payloads {
		if !slices.Contains(recorded, p.event) {
			recorded = append(recorded, p.event)
		}
	}
	if slices.Sort(recorded); !slices.Equal(recorded, handled()) {
		t.Errorf("payloads are recorded for %q, want %q", recorded, handled())
	}
}

// TestHandlersCoverEveryEvent checks that Handlers has one field per
// decoded event, named after it.
func TestHandlersCoverEveryEvent(t *testing.T) {
	var fields []string
	for f := range reflect.TypeFor[Handlers]().Fields() {
		fields = append(fields, f.Name)
	}
	if slices.Sort(fields); !slices.Equal(fields, handled()) {
		t.Errorf("Handlers has fields %q, want %q", fields, handled())
	}
}
