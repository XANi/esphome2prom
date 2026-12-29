package queue

import (
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"testing"
)

// TestTemperatureConversion checks values are converted without rounding
func TestTemperatureConversion(t *testing.T) {
	for _, tc := range []struct {
		unit   string
		in     string
		expect float64
	}{
		{"°C", "21.537", 21.537},
		{"°F", "70.1", (70.1 - 32) * 5 / 9}, // 21.1666..., not 21.2
		{"K", "294.687", 294.687 - 273.15},
	} {
		log, _ := testLogger()
		out := make(chan Metric, 1)
		s := NewTemperatureSensor(log, ESPHomeDiscovery{Unit: tc.unit, Name: "t", Dev: &ESPHomeDev{Name: "dev"}}, out)
		require.NoError(t, s.ProcessMessage(testMessage{payload: tc.in}))
		m := <-out
		assert.InDelta(t, tc.expect, m.Value, 1e-9, tc.unit)
	}
}
