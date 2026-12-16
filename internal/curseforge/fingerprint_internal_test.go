package curseforge

import (
	"bytes"
	"encoding/binary"
	"math/rand/v2"
	"runtime"
	"testing"
)

// shortReads hands out at most 7 bytes per Read: the 4-byte blocks of the
// hash then straddle reads.
type shortReads struct{ *bytes.Reader }

func (s shortReads) Read(p []byte) (int, error) { return s.Reader.Read(p[:min(len(p), 7)]) }

func TestFingerprintStreamsInConstantMemory(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	data := make([]byte, 32<<20)
	for i := range data {
		data[i] = byte(rnd.IntN(256))
		if rnd.IntN(20) == 0 {
			data[i] = " \t\r\n"[rnd.IntN(4)]
		}
	}
	kept := make([]byte, 0, len(data))
	for _, b := range data {
		if b != 9 && b != 10 && b != 13 && b != 32 {
			kept = append(kept, b)
		}
	}
	want := murmur2(kept, 1)

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	got, err := Fingerprint(bytes.NewReader(data))
	runtime.ReadMemStats(&after)
	if err != nil || got != want {
		t.Fatalf("Fingerprint = %d, %v; want %d", got, err, want)
	}
	if used := after.TotalAlloc - before.TotalAlloc; used > 1<<20 {
		t.Fatalf("allocated %d bytes for a 32 MiB file", used)
	}
	if got, err := Fingerprint(shortReads{bytes.NewReader(data[:1<<20+3])}); err != nil || got != murmur2(filterWS(data[:1<<20+3]), 1) {
		t.Fatalf("short reads: %d, %v", got, err)
	}
}

func filterWS(data []byte) []byte {
	out := []byte{}
	for _, b := range data {
		if b != 9 && b != 10 && b != 13 && b != 32 {
			out = append(out, b)
		}
	}
	return out
}

// murmur2 is the textbook MurmurHash2, the reference Fingerprint must match.
func murmur2(data []byte, seed uint32) uint32 {
	const m = 0x5bd1e995
	h := seed ^ uint32(len(data))
	for len(data) >= 4 {
		k := binary.LittleEndian.Uint32(data)
		k *= m
		k ^= k >> 24
		k *= m
		h *= m
		h ^= k
		data = data[4:]
	}
	switch len(data) {
	case 3:
		h ^= uint32(data[2]) << 16
		fallthrough
	case 2:
		h ^= uint32(data[1]) << 8
		fallthrough
	case 1:
		h ^= uint32(data[0])
		h *= m
	}
	h ^= h >> 13
	h *= m
	h ^= h >> 15
	return h
}
