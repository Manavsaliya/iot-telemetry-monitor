package device

import (
	"fmt"
	"math"
	"math/rand"
	"time"

	"github.com/manav/iot-telemetry-monitor/simulator/internal/config"
	"github.com/manav/iot-telemetry-monitor/simulator/internal/model"
)

// One virtual sensor: fixed id and location, plus its own random-walk state.
type Device struct {
	ID       string
	Lat, Lon float64
	walk     *model.Walk
}

// NewFleet builds cfg.DeviceCount devices with fixed random locations in the bbox.
func NewFleet(cfg config.Config, rng *rand.Rand) ([]*Device, error) {
	// Per-device overrides from config (custom location or base temperature).
	byID := map[string]config.DeviceOverride{}
	for _, o := range cfg.Overrides {
		byID[o.ID] = o
	}

	fleet := make([]*Device, 0, cfg.DeviceCount)
	for i := 1; i <= cfg.DeviceCount; i++ {
		// Ids look like <prefix>-001, -002, ...
		id := fmt.Sprintf("%s-%03d", cfg.DevicePrefix, i)
		// Random spot, kept a minimum distance from other devices.
		lat, lon, ok := pickLocation(cfg, rng, fleet)
		if !ok {
			return nil, fmt.Errorf("cannot place %s with SIM_MIN_SEPARATION_KM=%v in bbox", id, cfg.MinSeparation)
		}
		// Each device gets its own typical temperature (18-32 C).
		base := 18 + rng.Float64()*14
		// Apply overrides if configured.
		if o, has := byID[id]; has {
			if o.Lat != nil {
				lat = *o.Lat
			}
			if o.Lon != nil {
				lon = *o.Lon
			}
			if o.BaseTemp != nil {
				base = *o.BaseTemp
			}
		}
		// Reject impossible coordinates.
		if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
			return nil, fmt.Errorf("%s: override location out of range", id)
		}
		fleet = append(fleet, &Device{ID: id, Lat: lat, Lon: lon, walk: model.NewWalk(rng, base)})
	}
	return fleet, nil
}

// Tries up to 200 random spots until one is far enough from all others.
func pickLocation(cfg config.Config, rng *rand.Rand, placed []*Device) (lat, lon float64, ok bool) {
	for range 200 {
		lat = cfg.MinLat + rng.Float64()*(cfg.MaxLat-cfg.MinLat)
		lon = cfg.MinLon + rng.Float64()*(cfg.MaxLon-cfg.MinLon)
		far := true
		for _, d := range placed {
			if haversineKm(lat, lon, d.Lat, d.Lon) < cfg.MinSeparation {
				far = false
				break
			}
		}
		if far {
			return lat, lon, true
		}
	}
	return 0, 0, false
}

// Next produces the payload for time t.
func (d *Device) Next(t time.Time) model.Payload {
	t = t.UTC()
	// Seconds since midnight UTC, used for the day/night cycle.
	secs := float64(t.Hour()*3600 + t.Minute()*60 + t.Second())
	// Move temperature and humidity one small step.
	temp, hum := d.walk.Step(2 * math.Pi * secs / 86400)
	return model.Payload{
		DeviceID:    d.ID,
		Timestamp:   t.Format(time.RFC3339),
		Temperature: temp,
		Humidity:    hum,
		Location:    model.Location{Latitude: round6(d.Lat), Longitude: round6(d.Lon)},
	}
}

// Distance between two lat/lon points in km.
func haversineKm(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371.0
	rad := math.Pi / 180
	dLat, dLon := (lat2-lat1)*rad, (lon2-lon1)*rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Asin(math.Sqrt(a))
}

// Round to 6 decimals (about 10 cm).
func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }
