package curseforge

import (
	"encoding/binary"
	"io"
)

const murmurM = 0x5bd1e995

func whitespace(b byte) bool { return b == 9 || b == 10 || b == 13 || b == 32 }

// Fingerprint is CurseForge's file fingerprint: MurmurHash2 (seed 1) of the
// file without its whitespace bytes (tab, line feed, carriage return, space).
// The hash starts from the length, so r is read twice, in constant memory.
func Fingerprint(r io.ReadSeeker) (uint32, error) {
	buf := make([]byte, 32<<10)
	var n uint32
	if err := each(r, buf, func(chunk []byte) {
		for _, b := range chunk {
			if !whitespace(b) {
				n++
			}
		}
	}); err != nil {
		return 0, err
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	h := 1 ^ n
	var block [4]byte
	t := 0
	if err := each(r, buf, func(chunk []byte) {
		for _, b := range chunk {
			if whitespace(b) {
				continue
			}
			block[t] = b
			if t++; t == 4 {
				k := binary.LittleEndian.Uint32(block[:])
				k *= murmurM
				k ^= k >> 24
				k *= murmurM
				h *= murmurM
				h ^= k
				t = 0
			}
		}
	}); err != nil {
		return 0, err
	}
	switch t {
	case 3:
		h ^= uint32(block[2]) << 16
		fallthrough
	case 2:
		h ^= uint32(block[1]) << 8
		fallthrough
	case 1:
		h ^= uint32(block[0])
		h *= murmurM
	}
	h ^= h >> 13
	h *= murmurM
	h ^= h >> 15
	return h, nil
}

// each hands r's content to f, one buffer at a time.
func each(r io.Reader, buf []byte, f func([]byte)) error {
	for {
		k, err := r.Read(buf)
		f(buf[:k])
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
