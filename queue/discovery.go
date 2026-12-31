package queue

type ESPHomeDiscovery struct {
	// https://www.home-assistant.io/integrations/sensor/#device-class
	DeviceClass DeviceClass `json:"dev_cla"`
	Unit        string      `json:"unit_of_meas"`
	// https://developers.home-assistant.io/docs/core/entity/sensor/#available-state-classes
	StateClass        string `json:"stat_cla"`
	Name              string `json:"name"`
	StateTopic        string `json:"stat_t"`
	CommandTopic      string `json:"cmd_t"`
	AvailabilityTopic string `json:"avty_t"`
	UniqID            string `json:"uniq_id"`
	// climate entities have no StateTopic, each value has its own topic
	CurrentTemperatureTopic string `json:"curr_temp_t"`
	TargetTemperatureTopic  string `json:"temp_stat_t"`
	// TemperatureUnit is the climate one, "C" or "F"
	TemperatureUnit string      `json:"temp_unit"`
	Dev             *ESPHomeDev `json:"dev"`
}

type ESPHomeDev struct {
	ID              string     `json:"ids"`
	Name            string     `json:"name"`
	SoftwareVersion string     `json:"sw"`
	Model           string     `json:"mdl"`
	Manufacturer    string     `json:"mf"`
	Cns             [][]string `json:"cns"`
}
