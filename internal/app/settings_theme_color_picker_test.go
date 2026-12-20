package app

import (
	"math"
	"testing"
)

func TestXterm256ToRGBBounds(t *testing.T) {
	for n, want := range map[int][3]int{
		math.MinInt: {}, -1: {}, 0: {}, 15: {255, 255, 255},
		16: {}, 231: {255, 255, 255}, 232: {8, 8, 8},
		255: {238, 238, 238}, 256: {238, 238, 238}, math.MaxInt: {238, 238, 238},
	} {
		if got := xterm256ToRGB(n); got != want {
			t.Errorf("xterm256ToRGB(%d) = %v, want %v", n, got, want)
		}
	}
	for n := range 256 {
		for _, component := range xterm256ToRGB(n) {
			if component < 0 || component > 255 {
				t.Fatalf("color %d has invalid component %d", n, component)
			}
		}
	}
}
