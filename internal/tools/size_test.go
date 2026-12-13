package tools

import (
	"math"
	"testing"
)

func TestParseSize(t *testing.T) {
	for _, c := range []struct {
		in string
		mm float64
		ok bool
	}{
		{"10mm", 10, true},
		{"10 mm", 10, true},
		{"10 MM", 10, true},
		{"1.5 cm", 15, true},
		{"1,5 cm", 15, true},
		{"2 m", 2000, true},
		{"3/8", 9.525, true},
		{`3/8"`, 9.525, true},
		{"3/8 in", 9.525, true},
		{"3/8″", 9.525, true},
		{"1-1/4", 31.75, true},
		{"1 1/4 in", 31.75, true},
		{"0.375in", 9.525, true},
		{".5 inch", 12.7, true},
		{"2 ft", 609.6, true},
		{"  12 mm  ", 12, true},
		{"10", 0, false},
		{"0.375", 0, false},
		{"", 0, false},
		{"hammer", 0, false},
		{"trim", 0, false},
		{"pin", 0, false},
		{"0 mm", 0, false},
		{"0/8", 0, false},
		{"3/0", 0, false},
		{"1/2 mm", 0, false},
		{"1e3 mm", 0, false},
		{"-5 mm", 0, false},
		{"10 mm socket", 0, false},
	} {
		mm, ok := ParseSize(c.in)
		if ok != c.ok || math.Abs(mm-c.mm) > 1e-9 {
			t.Errorf("ParseSize(%q) = %v, %v; want %v, %v", c.in, mm, ok, c.mm, c.ok)
		}
	}
}
