package queue

import (
	"encoding/json"
	"fmt"
	"github.com/XANi/promwriter"
	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/k0kubun/pp/v3"
	"go.uber.org/zap"
	"log"
	"net/url"
	"strings"
	"sync"
	"time"
)

type Queue struct {
	client    mqtt.Client
	cfg       *Config
	l         *zap.SugaredLogger
	sensorMap map[string]Sensor
	// discovery config topic -> state topics, so empty (removal) configs can
	// find their sensors. More than one for entities like climate that publish
	// each value on its own topic
	configMap map[string][]string
	sendQueue chan Metric
	sync.RWMutex
}

type Config struct {
	MQTTAddr    string
	Logger      *zap.SugaredLogger
	ExtraLabels map[string]string
	// WriteURL is the prometheus remote write endpoint
	WriteURL string
	Prefix   string
	Debug    bool
	// process retained state messages. Off by default as they carry a value from unknown time in the past
	UseRetainedState bool
}

func New(cfg *Config) (*Queue, error) {
	mqttURL, err := url.Parse(cfg.MQTTAddr)
	if err != nil {
		return nil, fmt.Errorf("cannot parse MQTT URL: %w", err)
	}
	q := &Queue{
		sensorMap: map[string]Sensor{},
		configMap: map[string][]string{},
		cfg:       cfg,
		sendQueue: make(chan Metric, 128),
		l:         cfg.Logger,
	}
	p, _ := mqttURL.User.Password()

	opts := mqtt.NewClientOptions().
		AddBroker(cfg.MQTTAddr).
		SetUsername(mqttURL.User.Username()).
		SetPassword(p).
		SetClientID("esphome2prom" + randomString(32)). // this need to be unique, else we get disconnect
		SetKeepAlive(20 * time.Second).
		SetPingTimeout(10 * time.Second).
		SetConnectRetry(true).
		SetConnectRetryInterval(30 * time.Second).
		SetAutoReconnect(true).
		SetReconnectingHandler(func(client mqtt.Client, options *mqtt.ClientOptions) {
			cfg.Logger.Warnf("reconnecting to MQ")
		}).SetConnectionLostHandler(func(client mqtt.Client, err error) {
		cfg.Logger.Warnf("connection to MQTT lost: %v", err)
	}).SetOnConnectHandler(func(client mqtt.Client) {
		cfg.Logger.Infof("connected to MQTT")
		q.addSubscriptions()
	})
	client := mqtt.NewClient(opts)
	q.client = client

	if token := client.Connect(); token.Wait() {
		if token.Error() != nil {
			cfg.Logger.Panicf("err connecting: %s", token.Error())
		} else {
			cfg.Logger.Infof("connected to mqtt %s:%s", mqttURL.Hostname(), mqttURL.Port())
		}
	}
	go func() {
		failCount := 0
		for {
			time.Sleep(30 * time.Second)
			if !client.IsConnected() {
				failCount++
				failCount++
			} else if failCount > 0 {
				failCount--
			}
			if failCount > 10 {
				log.Panic("not connected for a while, exiting")
			}
		}
	}()
	//token := client.Publish("esphome/discover", 0, false, "hello mqtt")
	//token.Wait()
	promcfg := promwriter.Config{
		URL:              cfg.WriteURL,
		MaxBatchDuration: time.Second * 1,
		MaxBatchLength:   10,
		Logger:           cfg.Logger.Named("promwriter"),
	}
	pw, err := promwriter.New(promcfg)
	if err != nil {
		cfg.Logger.Panicw("promwriter", "err", err)
	}
	go func() {

		for ev := range q.sendQueue {
			metric := promwriter.Metric{
				Name:   cfg.Prefix + ev.Name,
				Labels: ev.Labels,
				TS:     ev.TS.UTC(),
				Value:  ev.Value,
			}
			for k, v := range cfg.ExtraLabels {
				ev.Labels[k] = v
			}
			err := pw.WriteMetric(metric)
			if err != nil {
				cfg.Logger.Warnf("error writing metric %+v: %s", metric, err)
			}
		}
	}()

	return q, nil
}

func (q *Queue) addSubscriptions() {
	q.l.Debugf("adding subscriptions")
	q.client.Subscribe("homeassistant/#", 0, func(c mqtt.Client, m mqtt.Message) {
		q.handleDiscovery(m)
	})
	// this path need to be pretty exact to not catch the discovery path from above
	q.client.Subscribe("+/sensor/+/state", 0, func(c mqtt.Client, m mqtt.Message) {
		q.handleState(m)
	})
	q.client.Subscribe("+/number/+/state", 0, func(c mqtt.Client, m mqtt.Message) {
		q.handleState(m)
	})
	// climate publishes every value under its own path, like
	// <node>/climate/<name>/current_temperature/state
	q.client.Subscribe("+/climate/+/+/state", 0, func(c mqtt.Client, m mqtt.Message) {
		q.handleState(m)
	})
}

func (q *Queue) handleDiscovery(m mqtt.Message) {
	d := ESPHomeDiscovery{}
	// wildcard must be last character in the topic so we can't just do `homeassistant/#/config` here
	if !strings.HasSuffix(m.Topic(), "/config") {
		return
	}
	// empty config is how HA/ESPHome signal removal of the entity
	if len(m.Payload()) == 0 {
		q.removeSensor(m.Topic())
		return
	}
	err := json.Unmarshal(m.Payload(), &d)
	if err != nil {
		q.cfg.Logger.Warnf("could not decode discovery %s: %s\n", m.Topic(), string(m.Payload()))
		return
	}
	if q.cfg.Debug {
		q.cfg.Logger.Debugf("received %s: %+v\n", m.Topic(), pp.Sprint(&d))
	}
	if strings.HasPrefix(d.Dev.Name, "ignoreme") {
		q.l.Infof("ignoring %s", m.Topic())
		return
	}
	if discoveryComponent(m.Topic()) == "climate" {
		q.addClimate(m.Topic(), d)
		return
	}
	// https://www.home-assistant.io/integrations/sensor/#device-class
	if d.StateTopic != "" {
		// number entities are settings (setpoints, PID gains) rather than
		// measurements, so they all go into one metric whatever their device
		// class, instead of mixing a temperature setpoint into "temperature"
		if discoveryComponent(m.Topic()) == "number" {
			d.DeviceClass = DeviceClassNumber
		}
		// some quantities have no HA device class at all (like Ah), recognize them by unit
		if d.DeviceClass == "" {
			if class, ok := deviceClassFromUnit(d.Unit); ok {
				d.DeviceClass = class
			}
		}
		sensorNotFound := false
		q.Lock()
		// forget the previous registration, the config might have changed state topic or device class
		q.forgetConfig(m.Topic())
		switch d.DeviceClass {
		case DeviceClassTemperature:
			q.sensorMap[d.StateTopic] = NewTemperatureSensor(q.l.Named(m.Topic()), d, q.sendQueue)
		case DeviceClassPressure:
			q.sensorMap[d.StateTopic] = NewPressureSensor(q.l.Named(m.Topic()), d, q.sendQueue)
		case DeviceClassHumidity:
			q.sensorMap[d.StateTopic] = NewHumiditySensor(q.l.Named(m.Topic()), d, q.sendQueue)
		case DeviceClassSignalStrength:
			q.sensorMap[d.StateTopic] = NewSignalStrengthSensor(q.l.Named(m.Topic()), d, q.sendQueue)
		case DeviceClassVoltage:
			q.sensorMap[d.StateTopic] = NewVoltageSensor(q.l.Named(m.Topic()), d, q.sendQueue)
		case DeviceClassCurrent:
			q.sensorMap[d.StateTopic] = NewCurrentSensor(q.l.Named(m.Topic()), d, q.sendQueue)
		case DeviceClassCO2:
			q.sensorMap[d.StateTopic] = NewCO2Sensor(q.l.Named(m.Topic()), d, q.sendQueue)
		case DeviceClassParticulate1:
			q.sensorMap[d.StateTopic] = NewParticulateSensor1(q.l.Named(m.Topic()), d, q.sendQueue)
		case DeviceClassParticulate25:
			q.sensorMap[d.StateTopic] = NewParticulateSensor25(q.l.Named(m.Topic()), d, q.sendQueue)
		case DeviceClassParticulate4:
			q.sensorMap[d.StateTopic] = NewParticulateSensor4(q.l.Named(m.Topic()), d, q.sendQueue)
		case DeviceClassParticulate10:
			q.sensorMap[d.StateTopic] = NewParticulateSensor10(q.l.Named(m.Topic()), d, q.sendQueue)
		case DeviceClassParticulateSize:
			q.sensorMap[d.StateTopic] = NewParticulateSensorCount10(q.l.Named(m.Topic()), d, q.sendQueue)
		case "": // ignore unrelated messages
			sensorNotFound = true
			// only numeric sensors carry an unit, switches, buttons and text sensors don't
			if d.Unit != "" {
				q.l.Infof("[%s] sensor without device class, unit [%s] not recognized, ignoring", m.Topic(), d.Unit)
			}
		default:
			// everything that is just "parse a number, convert the unit"
			// is handled by the conversion table in s_scalar_units.go
			if s := NewScalarSensor(q.l.Named(m.Topic()), d, q.sendQueue); s != nil {
				q.sensorMap[d.StateTopic] = s
			} else if s := NewTimestampSensor(q.l.Named(m.Topic()), d, q.sendQueue); s != nil {
				q.sensorMap[d.StateTopic] = s
			} else if nonNumericDeviceClass[d.DeviceClass] {
				sensorNotFound = true
				q.l.Debugf("[%s] ignoring non numeric device class [%s]", m.Topic(), d.DeviceClass)
			} else {
				sensorNotFound = true
				q.l.Infof("[%s] unknown device class [%s]", m.Topic(), d.DeviceClass)
			}
		}
		if !sensorNotFound {
			q.configMap[m.Topic()] = []string{d.StateTopic}
		}
		q.Unlock()
		if !sensorNotFound {
			q.l.Infof("adding %s sensor under %s", d.DeviceClass, d.StateTopic)
		}
	}
}

func (q *Queue) handleState(m mqtt.Message) {
	if strings.HasPrefix(m.Topic(), "homeassistant/") {
		return
	}
	if isIgnoredTopic(m.Topic()) {
		return
	}
	if m.Retained() && !q.cfg.UseRetainedState {
		if q.cfg.Debug {
			q.l.Debugf("ignoring retained state %s: %s", m.Topic(), string(m.Payload()))
		}
		return
	}
	q.RLock() // optimize that lock out
	if f, ok := q.sensorMap[m.Topic()]; ok {
		if q.cfg.Debug {
			q.l.Debugf("sensor %s: %s", m.Topic(), string(m.Payload()))
		}
		err := f.ProcessMessage(m)
		if err != nil {
			q.l.Warnf("could not process message %s: %s\n", m.Topic(), string(m.Payload()))
		}
	} else if q.cfg.Debug {
		q.l.Warnf("unhandled sensor: %s: %s", m.Topic(), string(m.Payload()))
	}
	q.RUnlock()
}

func (q *Queue) removeSensor(configTopic string) {
	q.Lock()
	defer q.Unlock()
	stateTopics, ok := q.configMap[configTopic]
	if !ok {
		return
	}
	q.forgetConfig(configTopic)
	q.l.Infof("removing sensor under %s (empty discovery config on %s)", strings.Join(stateTopics, ", "), configTopic)
}

// forgetConfig drops the sensors registered by given discovery config topic.
// Caller must hold the lock
func (q *Queue) forgetConfig(configTopic string) {
	for _, stateTopic := range q.configMap[configTopic] {
		delete(q.sensorMap, stateTopic)
	}
	delete(q.configMap, configTopic)
}

// addClimate registers the current and target temperature of a climate
// entity (thermostat), both as climate_temperature told apart by the "type"
// label. Modes, action and the min/max limits are ignored
func (q *Queue) addClimate(configTopic string, d ESPHomeDiscovery) {
	unit := d.TemperatureUnit
	if unit == "" {
		unit = "C" // the HA default
	}
	q.Lock()
	defer q.Unlock()
	// forget the previous registration, the config might have changed topics
	q.forgetConfig(configTopic)
	var topics []string
	for _, v := range []struct{ topic, typ string }{
		{d.CurrentTemperatureTopic, "current"},
		{d.TargetTemperatureTopic, "target"},
	} {
		if v.topic == "" {
			continue
		}
		s := NewTemperatureSensor(q.l.Named(configTopic), ESPHomeDiscovery{Name: d.Name, Unit: unit, Dev: d.Dev}, q.sendQueue)
		s.metric = "climate_temperature"
		s.labels = map[string]string{"type": v.typ}
		q.sensorMap[v.topic] = s
		topics = append(topics, v.topic)
		q.l.Infof("adding climate_temperature{type=%q} under %s", v.typ, v.topic)
	}
	if len(topics) > 0 {
		q.configMap[configTopic] = topics
	}
}

// discoveryComponent returns the entity type ("sensor", "number", ...) from
// a homeassistant/<component>/[<node_id>/]<object_id>/config discovery topic
func discoveryComponent(topic string) string {
	parts := strings.Split(topic, "/")
	if len(parts) < 2 {
		return ""
	}
	return parts[1]
}

// isIgnoredTopic returns true if any segment of the topic starts with "ignoreme"
func isIgnoredTopic(topic string) bool {
	for _, seg := range strings.Split(topic, "/") {
		if strings.HasPrefix(seg, "ignoreme") {
			return true
		}
	}
	return false
}
