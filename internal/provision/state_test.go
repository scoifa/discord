package provision

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoadStateMissingFileReturnsEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.json")
	state, err := LoadState(path, "100")
	if err != nil {
		t.Fatalf("LoadState on missing file: %v", err)
	}
	if len(state) != 0 {
		t.Fatalf("expected empty state, got %+v", state)
	}
}

func TestSaveAndLoadStateRoundTripAndOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	initial := State{
		"role:member":      {ID: "200"},
		"channel:announce": {Pending: true},
	}
	if err := SaveState(path, "100", initial); err != nil {
		t.Fatalf("SaveState initial: %v", err)
	}
	got, err := LoadState(path, "100")
	if err != nil {
		t.Fatalf("LoadState initial: %v", err)
	}
	if !reflect.DeepEqual(got, initial) {
		t.Fatalf("loaded state %+v != saved %+v", got, initial)
	}

	updated := State{
		"role:member":      {ID: "200"},
		"channel:announce": {ID: "300"},
	}
	if err := SaveState(path, "100", updated); err != nil {
		t.Fatalf("SaveState overwrite: %v", err)
	}
	got, err = LoadState(path, "100")
	if err != nil {
		t.Fatalf("LoadState overwrite: %v", err)
	}
	if !reflect.DeepEqual(got, updated) {
		t.Fatalf("reloaded state %+v != updated %+v", got, updated)
	}
}

func TestLoadStateRejectsInvalidFiles(t *testing.T) {
	tests := []struct {
		name    string
		content string
		wantErr string
	}{
		{
			name:    "malformed json",
			content: `{not-json`,
			wantErr: "invalid character",
		},
		{
			name:    "wrong guild",
			content: `{"Guild":"999","Bindings":{"role:member":{"id":"200"}}}`,
			wantErr: "does not belong to selected guild 100",
		},
		{
			name:    "null bindings",
			content: `{"Guild":"100","Bindings":null}`,
			wantErr: "does not belong to selected guild 100",
		},
		{
			name:    "non-snowflake binding id",
			content: `{"Guild":"100","Bindings":{"role:member":{"id":"abc"}}}`,
			wantErr: `invalid binding for "role:member"`,
		},
		{
			name:    "empty id without pending",
			content: `{"Guild":"100","Bindings":{"role:member":{}}}`,
			wantErr: `invalid binding for "role:member"`,
		},
		{
			name:    "duplicate binding ids",
			content: `{"Guild":"100","Bindings":{"role:a":{"id":"200"},"role:b":{"id":"200"}}}`,
			wantErr: "invalid binding for",
		},
		{
			name:    "binding id equals guild id",
			content: `{"Guild":"100","Bindings":{"role:member":{"id":"100"}}}`,
			wantErr: `invalid binding for "role:member"`,
		},
		{
			name:    "pending with non-empty id",
			content: `{"Guild":"100","Bindings":{"role:member":{"id":"200","pending":true}}}`,
			wantErr: `invalid binding for "role:member"`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := LoadState(path, "100")
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("got error %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestLockRejectsConcurrentCallerUntilReleased(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "100.json")
	unlock, err := Lock(path)
	if err != nil {
		t.Fatalf("first Lock: %v", err)
	}
	if _, err := Lock(path); err == nil || !strings.Contains(err.Error(), "lock provisioning state") {
		t.Fatalf("expected concurrent Lock failure, got %v", err)
	}
	unlock()

	unlock2, err := Lock(path)
	if err != nil {
		t.Fatalf("Lock after release: %v", err)
	}
	unlock2()
}
