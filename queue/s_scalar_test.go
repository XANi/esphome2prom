package queue

import (
	"fmt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
	"sort"
	"strings"
	"testing"
)

type testMessage struct {
	payload string
}

func (m testMessage) Duplicate() bool   { return false }
func (m testMessage) Qos() byte         { return 0 }
func (m testMessage) Retained() bool    { return false }
func (m testMessage) Topic() string     { return "test/sensor/test/state" }
func (m testMessage) MessageID() uint16 { return 0 }
func (m testMessage) Payload() []byte   { return []byte(m.payload) }
func (m testMessage) Ack()              {}

// testLogger returns a logger recording the entries so tests can assert that
// an unit was recognized instead of silently passed through
func testLogger() (*zap.SugaredLogger, *observer.ObservedLogs) {
	core, logs := observer.New(zapcore.DebugLevel)
	return zap.New(core).Sugar(), logs
}

// process runs one payload through the sensor for given device class/unit and
// returns the resulting metric
func process(t *testing.T, class DeviceClass, unit string, payload string) Metric {
	t.Helper()
	log, logs := testLogger()
	out := make(chan Metric, 1)
	d := ESPHomeDiscovery{
		DeviceClass: class,
		Unit:        unit,
		Name:        "s",
		StateTopic:  "test/sensor/test/state",
		Dev:         &ESPHomeDev{Name: "dev"},
	}
	var s Sensor
	if scalar := NewScalarSensor(log, d, out); scalar != nil {
		s = scalar
	} else if ts := NewTimestampSensor(log, d, out); ts != nil {
		s = ts
	}
	require.NotNil(t, s, "no sensor for device class %s", class)
	for _, e := range logs.All() {
		require.NotContains(t, e.Message, "unknown", "unit [%s] not recognized for %s", unit, class)
	}
	require.NoError(t, s.ProcessMessage(testMessage{payload: payload}))
	select {
	case m := <-out:
		return m
	default:
		t.Fatalf("no metric emitted")
		return Metric{}
	}
}

// TestScalarConversion checks one representative conversion per unit. Values
// are the ones the device class converts to its target unit
var conversionTests = []struct {
	class  DeviceClass
	unit   string
	in     string
	expect float64
}{
	{DeviceClassAbsoluteHumidity, "g/m³", "12.5", 12.5},
	{DeviceClassAbsoluteHumidity, "mg/m³", "12500", 12.5},
	{DeviceClassApparentPower, "mVA", "1500", 1.5},
	{DeviceClassApparentPower, "VA", "230", 230},
	{DeviceClassApparentPower, "kVA", "1.5", 1500},
	{DeviceClassArea, "m²", "10", 10},
	{DeviceClassArea, "cm²", "10000", 1},
	{DeviceClassArea, "km²", "1", 1e6},
	{DeviceClassArea, "mm²", "1000000", 1},
	{DeviceClassArea, "in²", "1", 0.00064516},
	{DeviceClassArea, "ft²", "1", 0.09290304},
	{DeviceClassArea, "yd²", "1", 0.83612736},
	{DeviceClassArea, "mi²", "1", 2589988.110336},
	{DeviceClassArea, "ac", "1", 4046.8564224},
	{DeviceClassArea, "ha", "1", 10000},
	{DeviceClassAtmosphericPressure, "mPa", "100000", 1},
	{DeviceClassAtmosphericPressure, "Pa", "101325", 1013.25},
	{DeviceClassAtmosphericPressure, "hPa", "1013.25", 1013.25},
	{DeviceClassAtmosphericPressure, "kPa", "101.325", 1013.25},
	{DeviceClassAtmosphericPressure, "bar", "1", 1000},
	{DeviceClassAtmosphericPressure, "cbar", "100", 1000},
	{DeviceClassAtmosphericPressure, "mbar", "1013.25", 1013.25},
	{DeviceClassAtmosphericPressure, "mmHg", "760", 1013.2500000000001},
	{DeviceClassAtmosphericPressure, "inHg", "1", 33.86389},
	{DeviceClassAtmosphericPressure, "inH₂O", "1", 2.490889},
	{DeviceClassAtmosphericPressure, "psi", "1", 68.94757293168361},
	{DeviceClassBattery, "%", "42", 42},
	{DeviceClassBattery, "", "42", 42},
	{DeviceClassBloodGlucose, "mmol/L", "5.5", 5.5},
	{DeviceClassBloodGlucose, "mg/dL", "99.0858", 5.5},
	{DeviceClassCarbonMonoxide, "ppm", "5", 5},
	{DeviceClassCarbonMonoxide, "ppb", "5000", 5},
	{DeviceClassCarbonMonoxide, "µg/m³", "5", 5},
	{DeviceClassCarbonMonoxide, "mg/m³", "5", 5000},
	{DeviceClassCharge, "Ah", "2.5", 2.5},
	{DeviceClassCharge, "mAh", "2500", 2.5},
	{DeviceClassPercent, "%", "-12.5", -12.5},
	{DeviceClassConductivity, "S/cm", "1", 1e6},
	{DeviceClassConductivity, "mS/cm", "1", 1000},
	{DeviceClassConductivity, "µS/cm", "1413", 1413},
	{DeviceClassDataRate, "bit/s", "1", 1},
	{DeviceClassDataRate, "kbit/s", "1", 1000},
	{DeviceClassDataRate, "Mbit/s", "100", 1e8},
	{DeviceClassDataRate, "Gbit/s", "1", 1e9},
	{DeviceClassDataRate, "B/s", "1", 8},
	{DeviceClassDataRate, "kB/s", "1", 8000},
	{DeviceClassDataRate, "MB/s", "1", 8e6},
	{DeviceClassDataRate, "GB/s", "1", 8e9},
	{DeviceClassDataRate, "KiB/s", "1", 8192},
	{DeviceClassDataRate, "MiB/s", "1", 8388608},
	{DeviceClassDataRate, "GiB/s", "1", 8589934592},
	{DeviceClassDataSize, "bit", "8", 1},
	{DeviceClassDataSize, "kbit", "8", 1000},
	{DeviceClassDataSize, "Mbit", "8", 1e6},
	{DeviceClassDataSize, "Gbit", "8", 1e9},
	{DeviceClassDataSize, "B", "1", 1},
	{DeviceClassDataSize, "kB", "1", 1e3},
	{DeviceClassDataSize, "MB", "1", 1e6},
	{DeviceClassDataSize, "GB", "1", 1e9},
	{DeviceClassDataSize, "TB", "1", 1e12},
	{DeviceClassDataSize, "PB", "1", 1e15},
	{DeviceClassDataSize, "EB", "1", 1e18},
	{DeviceClassDataSize, "ZB", "1", 1e21},
	{DeviceClassDataSize, "YB", "1", 1e24},
	{DeviceClassDataSize, "KiB", "1", 1024},
	{DeviceClassDataSize, "MiB", "1", 1048576},
	{DeviceClassDataSize, "GiB", "1", 1073741824},
	{DeviceClassDataSize, "TiB", "1", 1099511627776},
	{DeviceClassDataSize, "PiB", "1", 1125899906842624},
	{DeviceClassDataSize, "EiB", "1", 1152921504606846976},
	{DeviceClassDataSize, "ZiB", "1", 1.1805916207174113e21},
	{DeviceClassDataSize, "YiB", "1", 1.2089258196146292e24},
	{DeviceClassDistance, "km", "1", 1000},
	{DeviceClassDistance, "m", "1", 1},
	{DeviceClassDistance, "cm", "100", 1},
	{DeviceClassDistance, "mm", "1000", 1},
	{DeviceClassDistance, "mi", "1", 1609.344},
	{DeviceClassDistance, "nmi", "1", 1852},
	{DeviceClassDistance, "yd", "1", 0.9144},
	{DeviceClassDistance, "in", "1", 0.0254},
	{DeviceClassDuration, "d", "1", 86400},
	{DeviceClassDuration, "h", "1", 3600},
	{DeviceClassDuration, "min", "1", 60},
	{DeviceClassDuration, "s", "1", 1},
	{DeviceClassDuration, "ms", "1000", 1},
	{DeviceClassDuration, "µs", "1000000", 1},
	{DeviceClassEnergy, "J", "3600000", 1},
	{DeviceClassEnergy, "kJ", "3600", 1},
	{DeviceClassEnergy, "MJ", "3.6", 1},
	{DeviceClassEnergy, "GJ", "1", 277.77777777777777},
	{DeviceClassEnergy, "mWh", "1000000", 1},
	{DeviceClassEnergy, "Wh", "1000", 1},
	{DeviceClassEnergy, "kWh", "1", 1},
	{DeviceClassEnergy, "MWh", "1", 1000},
	{DeviceClassEnergy, "GWh", "1", 1e6},
	{DeviceClassEnergy, "TWh", "1", 1e9},
	{DeviceClassEnergy, "cal", "1", 1.1622222222222223e-06},
	{DeviceClassEnergy, "kcal", "1000", 1.1622222222222223},
	{DeviceClassEnergy, "Mcal", "1", 1.1622222222222223},
	{DeviceClassEnergy, "Gcal", "1", 1162.2222222222222},
	{DeviceClassEnergyStorage, "kWh", "5", 5},
	{DeviceClassEnergyDistance, "kWh/100km", "18", 18},
	{DeviceClassEnergyDistance, "Wh/km", "180", 18},
	{DeviceClassEnergyDistance, "km/kWh", "5", 20},
	{DeviceClassEnergyDistance, "mi/kWh", "5", 12.4274238447646},
	{DeviceClassFrequency, "mHz", "1000", 1},
	{DeviceClassFrequency, "Hz", "50", 50},
	{DeviceClassFrequency, "kHz", "1", 1000},
	{DeviceClassFrequency, "MHz", "1", 1e6},
	{DeviceClassFrequency, "GHz", "2.4", 2.4e9},
	{DeviceClassGas, "L", "1000", 1},
	{DeviceClassGas, "m³", "1", 1},
	{DeviceClassGas, "ft³", "1", 0.028316846592},
	{DeviceClassGas, "CCF", "1", 2.8316846592},
	{DeviceClassGas, "MCF", "1", 28.316846592},
	{DeviceClassIlluminance, "lx", "500", 500},
	{DeviceClassIrradiance, "W/m²", "800", 800},
	{DeviceClassIrradiance, "BTU/(h⋅ft²)", "1", 3.1545907450630488},
	{DeviceClassMoisture, "%", "42", 42},
	{DeviceClassMoisture, "", "42", 42},
	{DeviceClassMonetary, "EUR", "12.34", 12.34},
	{DeviceClassMonetary, "PLN", "12.34", 12.34},
	{DeviceClassNitrogenDioxide, "ppb", "1000", 1},
	{DeviceClassNitrogenDioxide, "µg/m³", "40", 40},
	{DeviceClassNitrogenMonoxide, "µg/m³", "40", 40},
	{DeviceClassNitrousOxide, "µg/m³", "40", 40},
	{DeviceClassOzone, "ppb", "50", 0.05},
	{DeviceClassSulphurDioxide, "µg/m³", "20", 20},
	{DeviceClassVolatileOrganicCompounds, "µg/m³", "300", 300},
	{DeviceClassVolatileOrganicCompounds, "mg/m³", "0.3", 300},
	{DeviceClassVolatileOrganicCompoundsP, "ppm", "0.3", 0.3},
	{DeviceClassVolatileOrganicCompoundsP, "ppb", "300", 0.3},
	{DeviceClassPH, "pH", "7.2", 7.2},
	{DeviceClassPH, "", "7.2", 7.2},
	{DeviceClassPower, "mW", "1000", 1},
	{DeviceClassPower, "W", "230", 230},
	{DeviceClassPower, "kW", "1", 1000},
	{DeviceClassPower, "MW", "1", 1e6},
	{DeviceClassPower, "GW", "1", 1e9},
	{DeviceClassPower, "TW", "1", 1e12},
	{DeviceClassPowerFactor, "%", "95", 95},
	{DeviceClassPowerFactor, "", "0.95", 95},
	{DeviceClassPrecipitation, "mm", "10", 10},
	{DeviceClassPrecipitation, "cm", "1", 10},
	{DeviceClassPrecipitation, "in", "1", 25.4},
	{DeviceClassPrecipitationIntensity, "mm/h", "5", 5},
	{DeviceClassPrecipitationIntensity, "mm/d", "24", 1},
	{DeviceClassPrecipitationIntensity, "in/h", "1", 25.4},
	{DeviceClassPrecipitationIntensity, "in/d", "24", 25.4},
	{DeviceClassRadon, "Bq/m³", "100", 100},
	{DeviceClassRadon, "pCi/L", "1", 37},
	{DeviceClassReactiveEnergy, "varh", "1000", 1},
	{DeviceClassReactiveEnergy, "kvarh", "1", 1},
	{DeviceClassReactivePower, "mvar", "1000", 1},
	{DeviceClassReactivePower, "var", "50", 50},
	{DeviceClassReactivePower, "kvar", "1", 1000},
	{DeviceClassSoundPressure, "dB", "40", 40},
	{DeviceClassSoundPressure, "dBA", "40", 40},
	{DeviceClassSpeed, "m/s", "1", 1},
	{DeviceClassSpeed, "km/h", "3.6", 1},
	{DeviceClassSpeed, "mph", "1", 0.44704},
	{DeviceClassSpeed, "kn", "1", 0.5144444444444445},
	{DeviceClassSpeed, "ft/s", "1", 0.3048},
	{DeviceClassSpeed, "in/s", "1", 0.0254},
	{DeviceClassSpeed, "in/h", "3600", 0.0254},
	{DeviceClassSpeed, "in/d", "86400", 0.0254},
	{DeviceClassSpeed, "mm/s", "1000", 1},
	{DeviceClassSpeed, "mm/d", "86400000", 1},
	{DeviceClassTemperatureDelta, "K", "5", 5},
	{DeviceClassTemperatureDelta, "°C", "5", 5},
	{DeviceClassTemperatureDelta, "°F", "9", 5},
	{DeviceClassVolume, "L", "1000", 1},
	{DeviceClassVolume, "mL", "1000000", 1},
	{DeviceClassVolume, "gal", "1", 0.003785411784},
	{DeviceClassVolume, "fl. oz.", "1", 2.95735295625e-05},
	{DeviceClassVolume, "m³", "1", 1},
	{DeviceClassVolume, "ft³", "1", 0.028316846592},
	{DeviceClassVolume, "CCF", "1", 2.8316846592},
	{DeviceClassVolume, "MCF", "1", 28.316846592},
	{DeviceClassVolumeStorage, "L", "1000", 1},
	{DeviceClassWater, "m³", "12", 12},
	{DeviceClassWater, "gal", "1", 0.003785411784},
	{DeviceClassVolumeFlowRate, "m³/h", "1", 1},
	{DeviceClassVolumeFlowRate, "m³/min", "1", 60},
	{DeviceClassVolumeFlowRate, "m³/s", "1", 3600},
	{DeviceClassVolumeFlowRate, "ft³/min", "1", 1.69901079552},
	{DeviceClassVolumeFlowRate, "L/h", "1000", 1},
	{DeviceClassVolumeFlowRate, "L/min", "1", 0.06},
	{DeviceClassVolumeFlowRate, "L/s", "1", 3.6},
	{DeviceClassVolumeFlowRate, "mL/s", "1", 0.0036},
	{DeviceClassVolumeFlowRate, "gal/d", "24", 0.003785411784},
	{DeviceClassVolumeFlowRate, "gal/h", "1", 0.003785411784},
	{DeviceClassVolumeFlowRate, "gal/min", "1", 0.22712470704},
	{DeviceClassWeight, "kg", "1", 1},
	{DeviceClassWeight, "g", "1000", 1},
	{DeviceClassWeight, "mg", "1000000", 1},
	{DeviceClassWeight, "µg", "1000000000", 1},
	{DeviceClassWeight, "oz", "1", 0.028349523125},
	{DeviceClassWeight, "lb", "1", 0.45359237},
	{DeviceClassWeight, "st", "1", 6.35029318},
	{DeviceClassWindDirection, "°", "180", 180},
	{DeviceClassWindDirection, "", "180", 180},
	{DeviceClassWindSpeed, "m/s", "5", 5},
	{DeviceClassWindSpeed, "km/h", "18", 5},
	{DeviceClassWindSpeed, "mph", "1", 0.44704},
	{DeviceClassWindSpeed, "kn", "1", 0.5144444444444445},
	{DeviceClassWindSpeed, "ft/s", "1", 0.3048},
	{DeviceClassWindSpeed, "Beaufort", "4", 6.688},
}

func TestScalarConversion(t *testing.T) {
	for _, tt := range conversionTests {
		t.Run(fmt.Sprintf("%s/%s", tt.class, tt.unit), func(t *testing.T) {
			m := process(t, tt.class, tt.unit, tt.in)
			assert.InEpsilon(t, tt.expect, m.Value, 1e-9, "%s in %s", tt.class, tt.unit)
			assert.Equal(t, "dev", m.Labels["device"])
		})
	}
}

// TestScalarUnitLabel checks that device classes mixing incompatible
// dimensions tell them apart with an unit label, and that the rest do not emit one
func TestScalarUnitLabel(t *testing.T) {
	m := process(t, DeviceClassOzone, "µg/m³", "40")
	assert.Equal(t, "µg/m³", m.Labels["unit"])
	m = process(t, DeviceClassOzone, "ppb", "40")
	assert.Equal(t, "ppm", m.Labels["unit"])
	m = process(t, DeviceClassSoundPressure, "dBA", "40")
	assert.Equal(t, "dBA", m.Labels["unit"])
	m = process(t, DeviceClassPower, "W", "40")
	assert.NotContains(t, m.Labels, "unit")
}

// TestMonetary reports the amount unconverted and the ISO 4217 code as a
// "currency" label, accepting any code without warning about it
func TestMonetary(t *testing.T) {
	for _, currency := range []string{"EUR", "PLN", "USD", "CHF", "€"} {
		m := process(t, DeviceClassMonetary, currency, "12.34")
		assert.Equal(t, "monetary", m.Name)
		assert.Equal(t, 12.34, m.Value)
		assert.Equal(t, currency, m.Labels["currency"], "currency %s", currency)
		assert.NotContains(t, m.Labels, "unit")
	}
	// a sensor not reporting a currency still reports the amount
	m := process(t, DeviceClassMonetary, "", "12.34")
	assert.Equal(t, 12.34, m.Value)
	assert.NotContains(t, m.Labels, "currency")
}

// TestScalarVOCSharedMetric checks both VOC device classes land in one metric
func TestScalarVOCSharedMetric(t *testing.T) {
	mass := process(t, DeviceClassVolatileOrganicCompounds, "µg/m³", "300")
	parts := process(t, DeviceClassVolatileOrganicCompoundsP, "ppb", "300")
	assert.Equal(t, mass.Name, parts.Name)
	assert.NotEqual(t, mass.Labels["unit"], parts.Labels["unit"])
}

// TestScalarUnknownUnit passes the value through unconverted and warns
func TestScalarUnknownUnit(t *testing.T) {
	log, logs := testLogger()
	out := make(chan Metric, 1)
	s := NewScalarSensor(log, ESPHomeDiscovery{
		DeviceClass: DeviceClassPower, Unit: "horsepower",
		Name: "s", Dev: &ESPHomeDev{Name: "dev"},
	}, out)
	require.NotNil(t, s)
	require.NoError(t, s.ProcessMessage(testMessage{payload: "5"}))
	assert.Equal(t, float64(5), (<-out).Value)
	require.Len(t, logs.All(), 1)
	assert.Contains(t, logs.All()[0].Message, "unknown power unit")
}

// TestScalarCaseInsensitiveFallback accepts sloppy casing where it stays
// unambiguous, but must not guess between mW and MW
func TestScalarCaseInsensitiveFallback(t *testing.T) {
	assert.InEpsilon(t, 1000.0, process(t, DeviceClassPower, "KW", "1").Value, 1e-9)
	assert.InEpsilon(t, 1024.0, process(t, DeviceClassDataSize, "kib", "1").Value, 1e-9)

	def := scalarSensors[DeviceClassPower]
	_, ok := def.lookup("mw")
	assert.False(t, ok, "mw is ambiguous between mW and MW, must not be guessed")
	def = scalarSensors[DeviceClassFrequency]
	_, ok = def.lookup("mhz")
	assert.False(t, ok, "mhz is ambiguous between mHz and MHz, must not be guessed")
	def = scalarSensors[DeviceClassEnergy]
	_, ok = def.lookup("mwh")
	assert.False(t, ok, "mwh is ambiguous between mWh and MWh, must not be guessed")
}

func TestNormalizeUnit(t *testing.T) {
	for in, expect := range map[string]string{
		"µg/m³":       "ug/m3",
		"μg/m³":       "ug/m3",
		"m²":          "m2",
		"°C":          "degC",
		"°":           "deg",
		"inH₂O":       "inH2O",
		"BTU/(h⋅ft²)": "BTU/hft2",
		"fl. oz.":     "floz",
		"kWh/100km":   "kWh/100km",
		"%":           "%",
		"":            "",
	} {
		assert.Equal(t, expect, normalizeUnit(in), "normalizing %q", in)
	}
}

func TestTimestampSensor(t *testing.T) {
	for _, payload := range []string{
		"2026-09-03T12:00:00+00:00",
		"2026-09-03T12:00:00Z",
		"2026-09-03T14:00:00+02:00",
	} {
		assert.Equal(t, float64(1788436800), process(t, DeviceClassTimestamp, "", payload).Value, payload)
	}
	assert.Equal(t, float64(1788393600), process(t, DeviceClassDate, "", "2026-09-03").Value)
	assert.Equal(t, "uptime", process(t, DeviceClassUptime, "", "2026-09-03T12:00:00Z").Name)
}

// TestScalarAllUnitsCovered checks the conversion table is sane and that every
// unit in it is exercised by TestScalarConversion. Device classes sharing an
// unit table (energy and energy_storage, the gas concentration ones, the volume
// ones) only need to be covered once, so coverage is pooled per unit table
func TestScalarAllUnitsCovered(t *testing.T) {
	// signature identifies a shared unit table by its units and their factors.
	// The factors matter: battery and power_factor accept the same units but
	// convert an unitless value differently
	signature := func(def *scalarDef) string {
		units := make([]string, 0, len(def.units))
		for unit, c := range def.units {
			units = append(units, fmt.Sprintf("%s=%g/%s", unit, c.convert(1), c.unit))
		}
		sort.Strings(units)
		return strings.Join(units, ",")
	}
	tested := map[string]map[string]bool{}
	for _, tt := range conversionTests {
		def, ok := scalarSensors[tt.class]
		require.True(t, ok, "test references unhandled device class %s", tt.class)
		sig := signature(def)
		if tested[sig] == nil {
			tested[sig] = map[string]bool{}
		}
		tested[sig][normalizeUnit(tt.unit)] = true
	}
	for class, def := range scalarSensors {
		require.NotEmpty(t, def.metric, "%s has no metric name", class)
		require.NotEmpty(t, def.unit, "%s has no target unit", class)
		if def.passthrough {
			require.Empty(t, def.units, "passthrough %s accepts any unit, it should list none", class)
			require.NotEmpty(t, def.unitLabel, "passthrough %s must report the unit as a label", class)
			continue
		}
		require.NotEmpty(t, def.units, "%s has no units", class)
		for unit, c := range def.units {
			require.NotNil(t, c.convert, "%s/%s has no conversion", class, unit)
			require.Equal(t, unit, normalizeUnit(unit),
				"unit key %q of %s is not in normalized form", unit, class)
			assert.True(t, tested[signature(def)][unit],
				"unit %q of %s is not covered by TestScalarConversion", unit, class)
		}
	}
}

// TestDeviceClassesHandled checks every device class documented at
// https://www.home-assistant.io/integrations/sensor/#device-class either has a
// sensor implementation or is explicitly ignored as non numeric
func TestDeviceClassesHandled(t *testing.T) {
	// dedicated sensor types, handled by the switch in queue.go
	dedicated := map[DeviceClass]bool{
		DeviceClassTemperature:     true,
		DeviceClassPressure:        true,
		DeviceClassHumidity:        true,
		DeviceClassSignalStrength:  true,
		DeviceClassVoltage:         true,
		DeviceClassCurrent:         true,
		DeviceClassCO2:             true,
		DeviceClassParticulate1:    true,
		DeviceClassParticulate25:   true,
		DeviceClassParticulate4:    true,
		DeviceClassParticulate10:   true,
		DeviceClassParticulateSize: true,
	}
	documented := []DeviceClass{
		"absolute_humidity", "apparent_power", "aqi", "area", "atmospheric_pressure",
		"battery", "blood_glucose_concentration", "carbon_dioxide", "carbon_monoxide",
		"conductivity", "current", "data_rate", "data_size", "date", "distance",
		"duration", "energy", "energy_distance", "energy_storage", "enum", "frequency",
		"gas", "humidity", "illuminance", "irradiance", "moisture", "monetary",
		"nitrogen_dioxide", "nitrogen_monoxide", "nitrous_oxide", "ozone", "ph",
		"pm1", "pm25", "pm4", "pm10", "power_factor", "power", "precipitation",
		"precipitation_intensity", "pressure", "radon", "reactive_energy",
		"reactive_power", "signal_strength", "sound_pressure", "speed",
		"sulphur_dioxide", "temperature", "temperature_delta", "timestamp", "uptime",
		"volatile_organic_compounds", "volatile_organic_compounds_parts", "voltage",
		"volume", "volume_flow_rate", "volume_storage", "water", "weight",
		"wind_direction", "wind_speed",
	}
	for _, class := range documented {
		handled := dedicated[class] ||
			scalarSensors[class] != nil ||
			timestampSensors[class] != "" ||
			nonNumericDeviceClass[class]
		assert.True(t, handled, "device class %s is not handled", class)
	}
}
