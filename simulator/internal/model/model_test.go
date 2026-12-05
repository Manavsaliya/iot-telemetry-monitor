package model

import (
	"math"
	"math/rand"
	"testing"
)

func TestWalkSmoothAndBounded(t *testing.T) {
	w := NewWalk(rand.New(rand.NewSource(1)), 25)
	pt, ph := w.Temp, w.Hum
	for i := 0; i < 20000; i++ {
		temp, hum := w.Step(float64(i) * 0.01)
		if temp < TempMin || temp > TempMax || hum < HumMin || hum > HumMax {
			t.Fatalf("out of range at %d: %v %v", i, temp, hum)
		}
		if math.Abs(w.Temp-pt) > MaxTempStep+1e-9 || math.Abs(w.Hum-ph) > MaxHumStep+1e-9 {
			t.Fatalf("step too large at %d", i)
		}
		pt, ph = w.Temp, w.Hum
	}
}
