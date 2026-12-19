package logging

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"
)

// The logger is created before SetDefault, as a package-level var would be.
func TestFollowsSetDefault(t *testing.T) {
	log := New("krt").With("owner", "x")

	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	log.Debug("hello", "k", 1)

	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("want one JSON record, got %q: %v", buf.String(), err)
	}
	want := map[string]any{"level": "DEBUG", "msg": "hello", "component": "krt", "owner": "x", "k": float64(1)}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v (record %v)", k, got[k], v, got)
		}
	}
}
