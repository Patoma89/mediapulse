package ffmpeg

import (
	"bytes"
	"strings"
	"testing"
)

func TestTailBufferBoundsMemory(t *testing.T) {
	tb := &tailBuffer{max: maxStderrTailBytes}
	prefix := bytes.Repeat([]byte("A"), maxStderrTailBytes+4096)
	suffix := []byte("FINAL_ERROR_LINE")

	if _, err := tb.Write(prefix); err != nil {
		t.Fatalf("write prefix failed: %v", err)
	}
	if _, err := tb.Write(suffix); err != nil {
		t.Fatalf("write suffix failed: %v", err)
	}

	out := tb.String()
	if len(out) != maxStderrTailBytes {
		t.Fatalf("expected tailBuffer len=%d, got %d", maxStderrTailBytes, len(out))
	}
	if !strings.HasSuffix(out, string(suffix)) {
		t.Fatalf("expected tailBuffer to keep trailing suffix")
	}

	// Single oversized write replaces buffer cleanly
	big := bytes.Repeat([]byte("B"), maxStderrTailBytes*2)
	if _, err := tb.Write(big); err != nil {
		t.Fatalf("write big failed: %v", err)
	}
	if len(tb.String()) != maxStderrTailBytes || !strings.HasPrefix(tb.String(), "BBBB") {
		t.Fatalf("unexpected tailBuffer after oversized write: len=%d", len(tb.String()))
	}
}
