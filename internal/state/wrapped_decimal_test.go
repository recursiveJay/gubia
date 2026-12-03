package state

import "testing"

// WrappedDecimal reads digits as a decimal number: leading zeros change nothing,
// and a number too large for 64 bits wraps around.
func TestWrappedDecimal(t *testing.T) {
	cases := []struct {
		digits string
		want   int64
	}{
		{"0", 0},
		{"08", 8},
		{"09", 9},
		{"010", 10},
		{"9223372036854775807", 9223372036854775807},
		{"18446744073709551616", 0},
		{"18446744073709551618", 2},
		{"0018446744073709551618", 2},
	}
	for _, c := range cases {
		if got := WrappedDecimal(c.digits); got != c.want {
			t.Errorf("WrappedDecimal(%q) = %d, want %d", c.digits, got, c.want)
		}
	}
}
