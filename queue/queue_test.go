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
		configMap: map[string]string{},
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
	assert.Equal(t, testStateTopic, q.configMap[testConfigTopic])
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
	assert.Equal(t, "dev/sensor/renamed/state", q.configMap[testConfigTopic])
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
