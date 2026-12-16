package servers

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"runtime"
	"testing"

	"warden/internal/curseforge"
)

func TestJarSumsUseConstantMemory(t *testing.T) {
	data := bytes.Repeat([]byte("PK\x03\x04 a jar, more or less\n"), 1<<20) // 28 MiB
	h := sha1.Sum(data)
	fp, _ := curseforge.Fingerprint(bytes.NewReader(data))

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	got, err := jarSumsOf(bytes.NewReader(data))
	runtime.ReadMemStats(&after)
	if err != nil || got.SHA1 != hex.EncodeToString(h[:]) || got.Fingerprint != fp {
		t.Fatalf("sums = %+v, %v", got, err)
	}
	if used := after.TotalAlloc - before.TotalAlloc; used > 1<<20 {
		t.Fatalf("allocated %d bytes for a 28 MiB jar", used)
	}
}
