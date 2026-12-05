package model

import (
	"math"
	"math/rand"
)

type Location struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// Payload is the frozen wire contract (docs/CONTRACTS.md).
type Payload struct {
	DeviceID    string   `json:"device_id"`
	Timestamp   string   `json:"timestamp"`
	Temperature float64  `json:"temperature_c"`
	Humidity    float64  `json:"humidity_pct"`
	Location    Location `json:"location"`
}

const (
	TempMin, TempMax = 15.0, 40.0
	HumMin, HumMax   = 20.0, 90.0
	MaxTempStep      = 0.3
	MaxHumStep       = 1.0
)

// Walk is a mean-reverting bounded random walk for temperature, with
// humidity driven inversely by temperature drift plus small noise.
type Walk struct {
	rng      *rand.Rand
	baseTemp float64
	baseHum  float64
	Temp     float64
	Hum      float64
}

func NewWalk(rng *rand.Rand, baseTemp float64) *Walk {
	baseTemp = clamp(baseTemp, TempMin, TempMax)
	baseHum := clamp(90-(baseTemp-15)*2.2+rng.NormFloat64()*3, HumMin, HumMax)
	return &Walk{rng: rng, baseTemp: baseTemp, baseHum: baseHum, Temp: baseTemp, Hum: baseHum}
}

// Step advances one tick; phase is the diurnal angle in radians.
func (w *Walk) Step(phase float64) (temp, hum float64) {
	target := w.baseTemp + 3*math.Sin(phase)
	dT := 0.1*(target-w.Temp) + w.rng.NormFloat64()*0.12
	dT = clamp(dT, -MaxTempStep, MaxTempStep)
	w.Temp = clamp(w.Temp+dT, TempMin, TempMax)

	dH := -1.5*dT + 0.05*(w.baseHum-w.Hum) + w.rng.NormFloat64()*0.2
	dH = clamp(dH, -MaxHumStep, MaxHumStep)
	w.Hum = clamp(w.Hum+dH, HumMin, HumMax)
	return round1(w.Temp), round1(w.Hum)
}

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }
func round1(v float64) float64        { return math.Round(v*10) / 10 }
