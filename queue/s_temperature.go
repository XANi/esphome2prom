package queue

import (
	"fmt"
	mqtt "github.com/eclipse/paho.mqtt.golang"
	"go.uber.org/zap"
	"strconv"
	"strings"
	"time"
)

var DeviceClassTemperature DeviceClass = "temperature"

type TemperatureSensor struct {
	// metric is "temperature" unless set otherwise, like for climate entities
	metric string
	// labels are added to the device and sensor ones
	labels     map[string]string
	device     string
	sensor     string
	conversion func(float64) float64
	queue      chan Metric
}

func (t *TemperatureSensor) ProcessMessage(msg mqtt.Message) error {
	metric := Metric{
		Name: t.metric,
		Labels: map[string]string{
			"device": t.device,
			"sensor": t.sensor,
		},
	}
	for k, v := range t.labels {
		metric.Labels[k] = v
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
func NewTemperatureSensor(log *zap.SugaredLogger, discovery ESPHomeDiscovery, out chan Metric) *TemperatureSensor {
	s := &TemperatureSensor{metric: "temperature", device: discovery.Dev.Name, sensor: discovery.Name}
	if strings.Contains(strings.ToUpper(discovery.Unit), "K") {
		s.conversion = func(k float64) (c float64) { return k - 273.15 }
	} else if strings.Contains(strings.ToUpper(discovery.Unit), "F") {
		s.conversion = func(f float64) (c float64) {
			return (f - 32.0) * (5.0 / 9.0)
		}
	} else {
		s.conversion = func(c float64) float64 { return c }
	}
	s.queue = out
	return s
}
