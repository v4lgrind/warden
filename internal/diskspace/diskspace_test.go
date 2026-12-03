package diskspace_test

import (
	"testing"

	"warden/internal/diskspace"
)

func TestUsage(t *testing.T) {
	free, total, err := diskspace.Usage(t.TempDir())
	if err != nil || total == 0 || free > total {
		t.Fatalf("free=%d total=%d err=%v", free, total, err)
	}
	if _, _, err := diskspace.Usage("/does/not/exist"); err == nil {
		t.Fatal("no error for a missing path")
	}
}
