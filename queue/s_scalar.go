package queue

import (
	"fmt"
	mqtt "github.com/eclipse/paho.mqtt.golang"
	"go.uber.org/zap"
	"strconv"
	"strings"
	"time"
)

// ScalarSensor handles every device class that boils down to "parse a number,
// convert the unit, send it". The per-class metric name and unit conversions
// live in scalarSensors in s_scalar_units.go
type ScalarSensor struct {
	device string
	sensor string
	metric string
	// unit is only set for device classes mixing incompatible dimensions
	// (like ppm and µg/m³ for gas concentration), else it stays empty
	unit       string
	conversion func(float64) float64
	queue      chan Metric
}

func (t *ScalarSensor) ProcessMessage(msg mqtt.Message) error {
	metric := Metric{
		Name: t.metric,
		Labels: map[string]string{
			"device": t.device,
			"sensor": t.sensor,
		},
	}
	if t.unit != "" {
		metric.Labels["unit"] = t.unit
	}
	v, err := strconv.ParseFloat(string(msg.Payload()), 64)
	if err != nil {
		return fmt.Errorf("error parsing[%s]:%s", string(msg.Payload()), err)
	}
	metric.Value = t.conversion(v)
	metric.TS = time.Now()
	select {
	case t.queue <- metric:
		return nil
	case <-time.After(time.Second):
		return fmt.Errorf("timeout on send queue")
	}
}

// NewScalarSensor returns nil if the device class is not handled by the
// conversion table so the caller can try the remaining sensor types
func NewScalarSensor(log *zap.SugaredLogger, discovery ESPHomeDiscovery, out chan Metric) *ScalarSensor {
	def, ok := scalarSensors[discovery.DeviceClass]
	if !ok {
		return nil
	}
	s := &ScalarSensor{
		device: discovery.Dev.Name,
		sensor: discovery.Name,
		metric: def.metric,
		queue:  out,
	}
	c, ok := def.lookup(discovery.Unit)
	if !ok {
		log.Warnf("sensor [%s/%s] has unknown %s unit [%s], passing value through unconverted",
			discovery.Dev.Name, discovery.Name, discovery.DeviceClass, discovery.Unit)
		s.conversion = func(v float64) float64 { return v }
		if def.unitLabel {
			s.unit = discovery.Unit
		}
		return s
	}
	s.conversion = c.convert
	if def.unitLabel {
		s.unit = c.unit
		if s.unit == "" {
			s.unit = def.unit
		}
	}
	return s
}

// lookup finds conversion for given unit. Units are matched case sensitively
// first because the case carries the SI prefix (mW vs MW), with a case
// insensitive retry for the units where that stays unambiguous
func (d *scalarDef) lookup(unit string) (scalarUnit, bool) {
	k := normalizeUnit(unit)
	if c, ok := d.units[k]; ok {
		return c, true
	}
	c, ok := d.lowerUnits[strings.ToLower(k)]
	return c, ok
}

var unitReplacer = strings.NewReplacer(
	"μ", "u", // greek small letter mu
	"µ", "u", // micro sign
	"³", "3",
	"²", "2",
	"₂", "2",
	"°", "deg",
)

// normalizeUnit rewrites the non-ASCII bits of a unit and drops the decorative
// characters so that eg. "µg/m³", "fl. oz." and "BTU/(h⋅ft²)" turn into plain
// lookup keys. Letter case is preserved
func normalizeUnit(unit string) string {
	var b strings.Builder
	for _, r := range unitReplacer.Replace(unit) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '/', r == '%':
			b.WriteRune(r)
		}
	}
	return b.String()
}
