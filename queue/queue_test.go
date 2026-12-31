package queue

import (
	"fmt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"testing"
)

type topicMessage struct {
	topic    string
	payload  string
	retained bool
}

func (m topicMessage) Duplicate() bool   { return false }
func (m topicMessage) Qos() byte         { return 0 }
func (m topicMessage) Retained() bool    { return m.retained }
func (m topicMessage) Topic() string     { return m.topic }
func (m topicMessage) MessageID() uint16 { return 0 }
func (m topicMessage) Payload() []byte   { return []byte(m.payload) }
func (m topicMessage) Ack()              {}

const (
	testConfigTopic = "homeassistant/sensor/dev/temp/config"
	testStateTopic  = "dev/sensor/temp/state"
)

func testQueue(useRetained bool) *Queue {
	log, _ := testLogger()
	return &Queue{
		cfg:       &Config{Logger: log, UseRetainedState: useRetained},
		l:         log,
		sensorMap: map[string]Sensor{},
		configMap: map[string][]string{},
		sendQueue: make(chan Metric, 16),
	}
}

func discovery(class, stateTopic, device string) string {
	return fmt.Sprintf(`{"dev_cla":%q,"unit_of_meas":"°C","name":"temp","stat_t":%q,"dev":{"name":%q}}`,
		class, stateTopic, device)
}

func (q *Queue) discover(configTopic, payload string) {
	q.handleDiscovery(topicMessage{topic: configTopic, payload: payload, retained: true})
}

// state sends a value to the state topic and returns how many metrics it produced
func (q *Queue) state(t *testing.T, topic string, retained bool) int {
	t.Helper()
	q.handleState(topicMessage{topic: topic, payload: "21.5", retained: retained})
	n := len(q.sendQueue)
	for len(q.sendQueue) > 0 {
		<-q.sendQueue
	}
	return n
}

func TestSensorAdd(t *testing.T) {
	q := testQueue(false)
	q.discover(testConfigTopic, discovery("temperature", testStateTopic, "dev"))
	require.Contains(t, q.sensorMap, testStateTopic)
	assert.Equal(t, []string{testStateTopic}, q.configMap[testConfigTopic])
	assert.Equal(t, 1, q.state(t, testStateTopic, false))
}

func TestSensorAddIgnored(t *testing.T) {
	q := testQueue(false)
	q.discover(testConfigTopic, discovery("temperature", testStateTopic, "ignoreme"))
	q.discover("homeassistant/sensor/ignoreme-weather/temp/config", discovery("temperature", "ignoreme-weather/sensor/temp/state", "ignoreme-weather"))
	q.discover("homeassistant/sensor/dev/temp/other", discovery("temperature", testStateTopic, "dev"))
	q.discover("homeassistant/sensor/dev/enum/config", discovery("enum", "dev/sensor/enum/state", "dev"))
	q.discover("homeassistant/sensor/dev/bad/config", "{not json")
	assert.Empty(t, q.sensorMap)
	assert.Empty(t, q.configMap)
}

// TestSensorNoDeviceClass checks sensors esphome sends without device class:
// the ones with an unit we know get a class from it, the rest are skipped
func TestSensorNoDeviceClass(t *testing.T) {
	q := testQueue(false)
	noClass := func(unit, stateTopic string) string {
		return fmt.Sprintf(`{"unit_of_meas":%q,"stat_cla":"measurement","name":"x","stat_t":%q,"dev":{"name":"weather"}}`,
			unit, stateTopic)
	}
	q.discover("homeassistant/sensor/weather/output_charge/config", noClass("Ah", "weather/sensor/output_charge/state"))
	q.discover("homeassistant/sensor/weather/mah/config", noClass("mAh", "weather/sensor/mah/state"))
	q.discover("homeassistant/sensor/weather/pid_error/config", noClass("%", "weather/sensor/pid_error/state"))
	q.discover("homeassistant/sensor/weather/celsius/config", noClass("C", "weather/sensor/celsius/state"))
	q.discover("homeassistant/sensor/weather/odd/config", noClass("furlongs", "weather/sensor/odd/state"))
	q.discover("homeassistant/sensor/weather/unitless/config", noClass("", "weather/sensor/unitless/state"))
	assert.Len(t, q.sensorMap, 3)

	q.handleState(topicMessage{topic: "weather/sensor/mah/state", payload: "1500"})
	require.Len(t, q.sendQueue, 1)
	m := <-q.sendQueue
	assert.Equal(t, "charge", m.Name)
	assert.InEpsilon(t, 1.5, m.Value, 1e-9)

	q.handleState(topicMessage{topic: "weather/sensor/pid_error/state", payload: "-12.5"})
	require.Len(t, q.sendQueue, 1)
	m = <-q.sendQueue
	assert.Equal(t, "percent", m.Name)
	assert.InEpsilon(t, -12.5, m.Value, 1e-9)
}

// TestNumberEntity checks number entities (settings like PID gains) all end
// up in the "number" metric, even ones carrying a sensor device class
func TestNumberEntity(t *testing.T) {
	q := testQueue(false)
	q.discover("homeassistant/number/boiler_ctrl/bedroom_pid_kd/config",
		`{"min":0,"max":5000,"step":1,"mode":"box","name":"Bedroom PID kd","ent_cat":"config",`+
			`"stat_t":"boiler_ctrl/number/bedroom_pid_kd/state","cmd_t":"boiler_ctrl/number/bedroom_pid_kd/command",`+
			`"dev":{"name":"boiler_ctrl"}}`)
	q.discover("homeassistant/number/boiler_ctrl/setpoint/config",
		`{"dev_cla":"temperature","unit_of_meas":"°C","name":"Setpoint",`+
			`"stat_t":"boiler_ctrl/number/setpoint/state","dev":{"name":"boiler_ctrl"}}`)
	require.Len(t, q.sensorMap, 2)

	q.handleState(topicMessage{topic: "boiler_ctrl/number/bedroom_pid_kd/state", payload: "120"})
	require.Len(t, q.sendQueue, 1)
	m := <-q.sendQueue
	assert.Equal(t, "number", m.Name)
	assert.Equal(t, 120.0, m.Value)
	assert.Equal(t, map[string]string{"device": "boiler_ctrl", "sensor": "Bedroom PID kd"}, m.Labels)

	q.handleState(topicMessage{topic: "boiler_ctrl/number/setpoint/state", payload: "21.5"})
	require.Len(t, q.sendQueue, 1)
	m = <-q.sendQueue
	assert.Equal(t, "number", m.Name)
	assert.Equal(t, 21.5, m.Value)
	assert.Equal(t, "°C", m.Labels["unit"])
}

func TestClimate(t *testing.T) {
	const configTopic = "homeassistant/climate/boiler_ctrl/bedroom_heating/config"
	q := testQueue(false)
	q.discover(configTopic, `{
		"curr_temp_t": "boiler_ctrl/climate/bedroom_heating/current_temperature/state",
		"mode_stat_t": "boiler_ctrl/climate/bedroom_heating/mode/state",
		"modes": ["off", "heat"],
		"temp_stat_t": "boiler_ctrl/climate/bedroom_heating/target_temperature/state",
		"min_temp": 10, "max_temp": 26, "temp_step": 0.1, "precision": 0.1,
		"temp_unit": "C",
		"act_t": "boiler_ctrl/climate/bedroom_heating/action/state",
		"name": "Bedroom Heating",
		"dev": {"name": "boiler_ctrl"}}`)
	require.Len(t, q.sensorMap, 2)

	for topic, expect := range map[string]struct {
		typ   string
		value float64
	}{
		"boiler_ctrl/climate/bedroom_heating/current_temperature/state": {"current", 20.37},
		"boiler_ctrl/climate/bedroom_heating/target_temperature/state":  {"target", 21.5},
	} {
		q.handleState(topicMessage{topic: topic, payload: fmt.Sprint(expect.value)})
		require.Len(t, q.sendQueue, 1, topic)
		m := <-q.sendQueue
		assert.Equal(t, "climate_temperature", m.Name)
		assert.Equal(t, expect.value, m.Value)
		assert.Equal(t, map[string]string{"device": "boiler_ctrl", "sensor": "Bedroom Heating", "type": expect.typ}, m.Labels)
	}
	q.handleState(topicMessage{topic: "boiler_ctrl/climate/bedroom_heating/mode/state", payload: "heat"})
	assert.Empty(t, q.sendQueue, "mode is not a metric")

	q.discover(configTopic, "")
	assert.Empty(t, q.sensorMap, "removal drops both temperatures")
	assert.Empty(t, q.configMap)
}

func TestClimateFahrenheit(t *testing.T) {
	q := testQueue(false)
	q.discover("homeassistant/climate/dev/hvac/config",
		`{"temp_stat_t":"dev/climate/hvac/target_temperature/state","temp_unit":"F","name":"hvac","dev":{"name":"dev"}}`)
	q.handleState(topicMessage{topic: "dev/climate/hvac/target_temperature/state", payload: "212"})
	require.Len(t, q.sendQueue, 1)
	m := <-q.sendQueue
	assert.Equal(t, "climate_temperature", m.Name)
	assert.Equal(t, "target", m.Labels["type"])
	assert.InDelta(t, 100, m.Value, 1e-9)
}

func TestSensorRemove(t *testing.T) {
	q := testQueue(false)
	q.discover(testConfigTopic, discovery("temperature", testStateTopic, "dev"))
	q.discover("homeassistant/sensor/dev/hum/config", discovery("humidity", "dev/sensor/hum/state", "dev"))
	require.Len(t, q.sensorMap, 2)

	q.discover(testConfigTopic, "")
	assert.NotContains(t, q.sensorMap, testStateTopic)
	assert.NotContains(t, q.configMap, testConfigTopic)
	assert.Equal(t, 0, q.state(t, testStateTopic, false))
	assert.Contains(t, q.sensorMap, "dev/sensor/hum/state", "other sensors must stay")
}

func TestSensorRemoveUnknown(t *testing.T) {
	q := testQueue(false)
	q.discover(testConfigTopic, discovery("temperature", testStateTopic, "dev"))
	q.discover("homeassistant/sensor/dev/never-seen/config", "")
	assert.Len(t, q.sensorMap, 1)
	assert.Len(t, q.configMap, 1)
}

func TestSensorStateTopicChange(t *testing.T) {
	q := testQueue(false)
	q.discover(testConfigTopic, discovery("temperature", testStateTopic, "dev"))
	q.discover(testConfigTopic, discovery("temperature", "dev/sensor/renamed/state", "dev"))
	assert.NotContains(t, q.sensorMap, testStateTopic)
	assert.Contains(t, q.sensorMap, "dev/sensor/renamed/state")
	assert.Equal(t, []string{"dev/sensor/renamed/state"}, q.configMap[testConfigTopic])
}

func TestSensorDeviceClassChangeToUnhandled(t *testing.T) {
	q := testQueue(false)
	q.discover(testConfigTopic, discovery("temperature", testStateTopic, "dev"))
	q.discover(testConfigTopic, discovery("enum", testStateTopic, "dev"))
	assert.Empty(t, q.sensorMap)
	assert.Empty(t, q.configMap)
}

func TestRetainedState(t *testing.T) {
	q := testQueue(false)
	q.discover(testConfigTopic, discovery("temperature", testStateTopic, "dev"))
	assert.Equal(t, 0, q.state(t, testStateTopic, true), "retained state should be ignored by default")
	assert.Equal(t, 1, q.state(t, testStateTopic, false))

	q = testQueue(true)
	q.discover(testConfigTopic, discovery("temperature", testStateTopic, "dev"))
	assert.Equal(t, 1, q.state(t, testStateTopic, true), "retained state should be used with UseRetainedState")
}
