package hash

import "testing"

// Changing any of these values would move users to other traffic buckets.
func TestSum32(t *testing.T) {
	tests := []struct {
		input string
		seed  uint32
		want  uint32
	}{
		{"", 0, 0},
		{"", 1, 0x514e28b7},
		{"hello", 0, 0x248bfa47},
		{"hello, world", 0, 0x149bbb7f},
		{"The quick brown fox jumps over the lazy dog", 0, 0x2e4ff723},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if got := Sum32(tt.input, tt.seed); got != tt.want {
				t.Errorf("Sum32(%q, %d) = %#x, want %#x", tt.input, tt.seed, got, tt.want)
			}
		})
	}
}
