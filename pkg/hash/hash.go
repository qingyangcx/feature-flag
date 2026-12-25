package hash

import "github.com/spaolacci/murmur3"

// Sum32 returns the 32-bit murmur3 hash of s.
//
// It uses the streaming hasher because murmur3.Sum32WithSeed (v1.1.0, the
// latest release) keeps a pointer in a uintptr and crashes under the pointer
// checks that `go test -race` turns on. Both give the same result.
func Sum32(s string, seed uint32) uint32 {
	h := murmur3.New32WithSeed(seed)
	h.Write([]byte(s))
	return h.Sum32()
}
