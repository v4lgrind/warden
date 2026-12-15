package curseforge

import (
	"bufio"
	"encoding/binary"
	"io"
)

// Fingerprint is CurseForge's file fingerprint: MurmurHash2 (seed 1) of the
// file without its whitespace bytes (tab, line feed, carriage return, space).
func Fingerprint(r io.Reader) (uint32, error) {
	data, err := io.ReadAll(bufio.NewReader(r))
	if err != nil {
		return 0, err
	}
	kept := data[:0]
	for _, b := range data {
		if b != 9 && b != 10 && b != 13 && b != 32 {
			kept = append(kept, b)
		}
	}
	return murmur2(kept, 1), nil
}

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
