package queue

import (
	"fmt"
	mqtt "github.com/eclipse/paho.mqtt.golang"
	"go.uber.org/zap"
	"strings"
	"time"
)

const (
	DeviceClassDate      DeviceClass = "date"
	DeviceClassTimestamp DeviceClass = "timestamp"
	// DeviceClassUptime is the timestamp the device booted at, not the elapsed
	// time. ESPHome sensors reporting elapsed seconds use "duration" instead
	DeviceClassUptime DeviceClass = "uptime"
)

var timestampSensors = map[DeviceClass]string{
	DeviceClassDate:      "date",
	DeviceClassTimestamp: "timestamp",
	DeviceClassUptime:    "uptime",
}

// timestampLayouts are tried in order. Home Assistant documents these states as
// ISO 8601 but is lax about how complete the value is
var timestampLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05Z07:00",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

// TimestampSensor exports an ISO 8601 state as unix epoch seconds
type TimestampSensor struct {
	device string
	sensor string
	metric string
	queue  chan Metric
}

func (t *TimestampSensor) ProcessMessage(msg mqtt.Message) error {
	metric := Metric{
		Name: t.metric,
		Labels: map[string]string{
			"device": t.device,
			"sensor": t.sensor,
		},
	}
	payload := strings.TrimSpace(string(msg.Payload()))
	var ts time.Time
	var err error
	for _, layout := range timestampLayouts {
		if ts, err = time.Parse(layout, payload); err == nil {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("error parsing[%s]:%s", payload, err)
	}
	// float64 has 53 bits of mantissa so epoch seconds keep sub-microsecond
	// resolution for the next few thousand years
	metric.Value = float64(ts.UnixNano()) / float64(time.Second)
	metric.TS = time.Now()
	select {
	case t.queue <- metric:
		return nil
	case <-time.After(time.Second):
		return fmt.Errorf("timeout on send queue")
	}
}

// NewTimestampSensor returns nil if the device class does not carry a timestamp
func NewTimestampSensor(log *zap.SugaredLogger, discovery ESPHomeDiscovery, out chan Metric) *TimestampSensor {
	metric, ok := timestampSensors[discovery.DeviceClass]
	if !ok {
		return nil
	}
	return &TimestampSensor{
		device: discovery.Dev.Name,
		sensor: discovery.Name,
		metric: metric,
		queue:  out,
	}
}
