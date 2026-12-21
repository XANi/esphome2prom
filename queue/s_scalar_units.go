package queue

import (
	"math"
	"strings"
)

// Device classes from https://www.home-assistant.io/integrations/sensor/#device-class
// handled by ScalarSensor. The ones with a dedicated sensor type (temperature,
// pressure, humidity, current, voltage, signal strength, CO2, particulate)
// are declared next to their implementation
const (
	DeviceClassAbsoluteHumidity DeviceClass = "absolute_humidity"
	DeviceClassApparentPower    DeviceClass = "apparent_power"
	DeviceClassArea             DeviceClass = "area"
	// DeviceClassAtmosphericPressure shares the metric name with
	// DeviceClassPressure, both end up in hPa
	DeviceClassAtmosphericPressure       DeviceClass = "atmospheric_pressure"
	DeviceClassBattery                   DeviceClass = "battery"
	DeviceClassBloodGlucose              DeviceClass = "blood_glucose_concentration"
	DeviceClassCarbonMonoxide            DeviceClass = "carbon_monoxide"
	DeviceClassConductivity              DeviceClass = "conductivity"
	DeviceClassDataRate                  DeviceClass = "data_rate"
	DeviceClassDataSize                  DeviceClass = "data_size"
	DeviceClassDistance                  DeviceClass = "distance"
	DeviceClassDuration                  DeviceClass = "duration"
	DeviceClassEnergy                    DeviceClass = "energy"
	DeviceClassEnergyDistance            DeviceClass = "energy_distance"
	DeviceClassEnergyStorage             DeviceClass = "energy_storage"
	DeviceClassFrequency                 DeviceClass = "frequency"
	DeviceClassGas                       DeviceClass = "gas"
	DeviceClassIlluminance               DeviceClass = "illuminance"
	DeviceClassIrradiance                DeviceClass = "irradiance"
	DeviceClassMoisture                  DeviceClass = "moisture"
	DeviceClassMonetary                  DeviceClass = "monetary"
	DeviceClassNitrogenDioxide           DeviceClass = "nitrogen_dioxide"
	DeviceClassNitrogenMonoxide          DeviceClass = "nitrogen_monoxide"
	DeviceClassNitrousOxide              DeviceClass = "nitrous_oxide"
	DeviceClassOzone                     DeviceClass = "ozone"
	DeviceClassPH                        DeviceClass = "ph"
	DeviceClassPower                     DeviceClass = "power"
	DeviceClassPowerFactor               DeviceClass = "power_factor"
	DeviceClassPrecipitation             DeviceClass = "precipitation"
	DeviceClassPrecipitationIntensity    DeviceClass = "precipitation_intensity"
	DeviceClassRadon                     DeviceClass = "radon"
	DeviceClassReactiveEnergy            DeviceClass = "reactive_energy"
	DeviceClassReactivePower             DeviceClass = "reactive_power"
	DeviceClassSoundPressure             DeviceClass = "sound_pressure"
	DeviceClassSpeed                     DeviceClass = "speed"
	DeviceClassSulphurDioxide            DeviceClass = "sulphur_dioxide"
	DeviceClassTemperatureDelta          DeviceClass = "temperature_delta"
	DeviceClassVolatileOrganicCompounds  DeviceClass = "volatile_organic_compounds"
	DeviceClassVolatileOrganicCompoundsP DeviceClass = "volatile_organic_compounds_parts"
	DeviceClassVolume                    DeviceClass = "volume"
	DeviceClassVolumeFlowRate            DeviceClass = "volume_flow_rate"
	DeviceClassVolumeStorage             DeviceClass = "volume_storage"
	DeviceClassWater                     DeviceClass = "water"
	DeviceClassWeight                    DeviceClass = "weight"
	DeviceClassWindDirection             DeviceClass = "wind_direction"
	DeviceClassWindSpeed                 DeviceClass = "wind_speed"
)

// DeviceClassCharge is not a Home Assistant device class: HA has none for
// electric charge, so esphome sends Ah sensors (battery monitors, coulomb
// counters) without any. Assigned by deviceClassFromUnit to such sensors
const DeviceClassCharge DeviceClass = "charge"

// DeviceClassPercent is not a Home Assistant device class either: generic
// percentages (PID output/error, valve position, duty cycle) have none.
// Assigned by deviceClassFromUnit to sensors reporting in % without a class
const DeviceClassPercent DeviceClass = "percent"

// unitOnlyDeviceClasses are picked for sensors without a device class when
// their unit matches one of the class units. Only for units that can't be
// mistaken for anything else: coulomb ("C") is left out as a bare "C" is more
// likely a temperature sensor missing its device class
var unitOnlyDeviceClasses = []DeviceClass{DeviceClassCharge, DeviceClassPercent}

// deviceClassFromUnit finds the device class for a sensor that has a unit but
// no device class
func deviceClassFromUnit(unit string) (DeviceClass, bool) {
	for _, class := range unitOnlyDeviceClasses {
		if _, ok := scalarSensors[class].lookup(unit); ok {
			return class, true
		}
	}
	return "", false
}

// DeviceClassNumber is not a Home Assistant device class: assigned to every
// number entity (a value settable from HA, like a PID gain or a setpoint),
// whatever device class it was discovered with
const DeviceClassNumber DeviceClass = "number"

// DeviceClassEnum carries non numeric state. Silently ignored instead of
// spamming the log with "unknown device class"
const DeviceClassEnum DeviceClass = "enum"

var nonNumericDeviceClass = map[DeviceClass]bool{
	DeviceClassEnum: true,
}

type scalarUnit struct {
	// convert turns the value into the device class target unit
	convert func(float64) float64
	// unit is the unit after conversion, used as the "unit" label value on
	// device classes that mix incompatible dimensions. Empty means the
	// device class default one
	unit string
}

type scalarDef struct {
	// metric is the prometheus metric name, without the configured prefix
	metric string
	// unit is the unit everything gets converted to
	unit string
	// unitLabel is the label name the unit is reported under, empty when
	// everything is converted to one unit. Only for device classes that can
	// report in dimensions we can't convert between, like ppm and µg/m³ for
	// gas concentration
	unitLabel string
	// passthrough accepts any unit, reports the value unconverted and puts the
	// unit into unitLabel as-is. For device classes whose units can neither be
	// converted nor sensibly enumerated, like the ISO 4217 code of monetary
	passthrough bool
	units       map[string]scalarUnit
	// lowerUnits is the lowercased version of units, generated in init() for
	// the keys that stay unambiguous when lowercased. mW and MW do not, mbar does
	lowerUnits map[string]scalarUnit
}

// unit conversion factors shared between device classes
const (
	inch    = 0.0254            // m
	foot3   = 0.028316846592    // m³
	gallon  = 0.003785411784    // m³, US liquid gallon
	fluidOz = 2.95735295625e-05 // m³, US fluid ounce
	// btuIT is the international table BTU in joules
	btuIT = 1055.05585262
	// calTh is the thermochemical calorie in joules
	calTh = 4.184
)

// conv is an unit converted by multiplying with a factor
func conv(factor float64) scalarUnit {
	return scalarUnit{convert: func(v float64) float64 { return v * factor }}
}

// convTo is conv for a device class that keeps the "unit" label
func convTo(unit string, factor float64) scalarUnit {
	return scalarUnit{unit: unit, convert: func(v float64) float64 { return v * factor }}
}

// convInv is an unit that is the reciprocal of the target one, like km/kWh
// against kWh/100km
func convInv(factor float64) scalarUnit {
	return scalarUnit{convert: func(v float64) float64 {
		if v == 0 {
			return math.Inf(1)
		}
		return factor / v
	}}
}

// scalarSensors maps device class to its metric name and accepted units.
// Everything is converted either to the SI unit or to the unit commonly used
// in Europe (hPa over Pa, kWh over J, m³/h over m³/s)
var scalarSensors = map[DeviceClass]*scalarDef{
	DeviceClassAbsoluteHumidity: {
		metric: "absolute_humidity", unit: "g/m³",
		units: map[string]scalarUnit{
			"g/m3":  conv(1),
			"mg/m3": conv(1e-3),
		},
	},
	DeviceClassApparentPower: {
		metric: "apparent_power", unit: "VA",
		units: map[string]scalarUnit{
			"mVA": conv(1e-3),
			"VA":  conv(1),
			"kVA": conv(1e3),
		},
	},
	DeviceClassArea: {
		metric: "area", unit: "m²",
		units: map[string]scalarUnit{
			"m2":  conv(1),
			"cm2": conv(1e-4),
			"km2": conv(1e6),
			"mm2": conv(1e-6),
			"in2": conv(inch * inch),
			"ft2": conv(144 * inch * inch),
			"yd2": conv(1296 * inch * inch),
			"mi2": conv(2589988.110336),
			"ac":  conv(4046.8564224),
			"ha":  conv(1e4),
		},
	},
	DeviceClassAtmosphericPressure: {
		metric: "pressure", unit: "hPa",
		units: map[string]scalarUnit{
			"mPa":   conv(1e-5),
			"Pa":    conv(1e-2),
			"hPa":   conv(1),
			"kPa":   conv(10),
			"bar":   conv(1e3),
			"cbar":  conv(10),
			"mbar":  conv(1),
			"mmHg":  conv(1.3332236842105263),
			"inHg":  conv(33.86389),
			"inH2O": conv(2.490889),
			"psi":   conv(68.94757293168361),
		},
	},
	DeviceClassBattery: {
		metric: "battery", unit: "%",
		units: map[string]scalarUnit{
			"%": conv(1),
			"":  conv(1),
		},
	},
	DeviceClassBloodGlucose: {
		metric: "blood_glucose", unit: "mmol/L",
		units: map[string]scalarUnit{
			"mmol/L": conv(1),
			// glucose molar mass is 180.156 g/mol
			"mg/dL": conv(1 / 18.0156),
		},
	},
	DeviceClassCarbonMonoxide: {
		metric: "carbon_monoxide", unit: "ppm", unitLabel: "unit",
		units: map[string]scalarUnit{
			"ppm":   convTo("ppm", 1),
			"ppb":   convTo("ppm", 1e-3),
			"ug/m3": convTo("µg/m³", 1),
			"mg/m3": convTo("µg/m³", 1e3),
		},
	},
	DeviceClassCharge: {
		metric: "charge", unit: "Ah",
		units: map[string]scalarUnit{
			"mAh": conv(1e-3),
			"Ah":  conv(1),
		},
	},
	DeviceClassPercent: {
		// no "" entry: a sensor without both unit and device class tells
		// nothing about what it measures
		metric: "percent", unit: "%",
		units: map[string]scalarUnit{
			"%": conv(1),
		},
	},
	DeviceClassNumber: {
		// settings can be in any unit or none, reported unconverted with the
		// unit as-is in the "unit" label (left out when there is no unit)
		metric: "number", unit: "as reported", unitLabel: "unit", passthrough: true,
	},
	DeviceClassConductivity: {
		metric: "conductivity", unit: "µS/cm",
		units: map[string]scalarUnit{
			"S/cm":  conv(1e6),
			"mS/cm": conv(1e3),
			"uS/cm": conv(1),
		},
	},
	DeviceClassDataRate: {
		metric: "data_rate", unit: "bit/s",
		units: map[string]scalarUnit{
			"bit/s":  conv(1),
			"kbit/s": conv(1e3),
			"Mbit/s": conv(1e6),
			"Gbit/s": conv(1e9),
			"B/s":    conv(8),
			"kB/s":   conv(8e3),
			"MB/s":   conv(8e6),
			"GB/s":   conv(8e9),
			"KiB/s":  conv(8 << 10),
			"MiB/s":  conv(8 << 20),
			"GiB/s":  conv(8 << 30),
		},
	},
	DeviceClassDataSize: {
		metric: "data_size", unit: "B",
		units: map[string]scalarUnit{
			"bit":  conv(1.0 / 8),
			"kbit": conv(1e3 / 8),
			"Mbit": conv(1e6 / 8),
			"Gbit": conv(1e9 / 8),
			"B":    conv(1),
			"kB":   conv(1e3),
			"MB":   conv(1e6),
			"GB":   conv(1e9),
			"TB":   conv(1e12),
			"PB":   conv(1e15),
			"EB":   conv(1e18),
			"ZB":   conv(1e21),
			"YB":   conv(1e24),
			"KiB":  conv(1 << 10),
			"MiB":  conv(1 << 20),
			"GiB":  conv(1 << 30),
			"TiB":  conv(1 << 40),
			"PiB":  conv(1 << 50),
			"EiB":  conv(1 << 60),
			"ZiB":  conv(math.Pow(1024, 7)),
			"YiB":  conv(math.Pow(1024, 8)),
		},
	},
	DeviceClassDistance: {
		metric: "distance", unit: "m",
		units: map[string]scalarUnit{
			"km":  conv(1e3),
			"m":   conv(1),
			"cm":  conv(1e-2),
			"mm":  conv(1e-3),
			"mi":  conv(63360 * inch),
			"nmi": conv(1852),
			"yd":  conv(36 * inch),
			"in":  conv(inch),
		},
	},
	DeviceClassDuration: {
		metric: "duration", unit: "s",
		units: map[string]scalarUnit{
			"d":   conv(86400),
			"h":   conv(3600),
			"min": conv(60),
			"s":   conv(1),
			"ms":  conv(1e-3),
			"us":  conv(1e-6),
		},
	},
	DeviceClassEnergy: {
		metric: "energy", unit: "kWh",
		units: energyUnits(),
	},
	DeviceClassEnergyStorage: {
		metric: "energy_storage", unit: "kWh",
		units: energyUnits(),
	},
	DeviceClassEnergyDistance: {
		metric: "energy_distance", unit: "kWh/100km",
		units: map[string]scalarUnit{
			"kWh/100km": conv(1),
			"Wh/km":     conv(0.1),
			"km/kWh":    convInv(100),
			"mi/kWh":    convInv(100 / 1.609344),
		},
	},
	DeviceClassFrequency: {
		metric: "frequency", unit: "Hz",
		units: map[string]scalarUnit{
			"mHz": conv(1e-3),
			"Hz":  conv(1),
			"kHz": conv(1e3),
			"MHz": conv(1e6),
			"GHz": conv(1e9),
		},
	},
	DeviceClassGas: {
		metric: "gas", unit: "m³",
		units: volumeUnits(),
	},
	DeviceClassIlluminance: {
		metric: "illuminance", unit: "lx",
		units: map[string]scalarUnit{
			"lx": conv(1),
		},
	},
	DeviceClassIrradiance: {
		metric: "irradiance", unit: "W/m²",
		units: map[string]scalarUnit{
			"W/m2": conv(1),
			// BTU/(h⋅ft²)
			"BTU/hft2": conv(btuIT / 3600 / (144 * inch * inch)),
		},
	},
	DeviceClassMoisture: {
		metric: "moisture", unit: "%",
		units: map[string]scalarUnit{
			"%": conv(1),
			"":  conv(1),
		},
	},
	DeviceClassMonetary: {
		// the state is an amount of money, the unit is an ISO 4217 code. There
		// is no fixed rate to convert between currencies so the code is
		// reported as a label and the amount is passed through
		metric: "monetary", unit: "ISO 4217", unitLabel: "currency", passthrough: true,
	},
	DeviceClassNitrogenDioxide: {
		metric: "nitrogen_dioxide", unit: "µg/m³", unitLabel: "unit",
		units: gasUnits(),
	},
	DeviceClassNitrogenMonoxide: {
		metric: "nitrogen_monoxide", unit: "µg/m³", unitLabel: "unit",
		units: gasUnits(),
	},
	DeviceClassNitrousOxide: {
		metric: "nitrous_oxide", unit: "µg/m³", unitLabel: "unit",
		units: gasUnits(),
	},
	DeviceClassOzone: {
		metric: "ozone", unit: "µg/m³", unitLabel: "unit",
		units: gasUnits(),
	},
	DeviceClassSulphurDioxide: {
		metric: "sulphur_dioxide", unit: "µg/m³", unitLabel: "unit",
		units: gasUnits(),
	},
	// both VOC device classes share the metric, the unit label tells the
	// mass concentration apart from the volumetric one
	DeviceClassVolatileOrganicCompounds: {
		metric: "voc", unit: "µg/m³", unitLabel: "unit",
		units: gasUnits(),
	},
	DeviceClassVolatileOrganicCompoundsP: {
		metric: "voc", unit: "ppm", unitLabel: "unit",
		units: gasUnits(),
	},
	DeviceClassPH: {
		metric: "ph", unit: "pH",
		units: map[string]scalarUnit{
			"pH": conv(1),
			"":   conv(1),
		},
	},
	DeviceClassPower: {
		metric: "power", unit: "W",
		units: map[string]scalarUnit{
			"mW": conv(1e-3),
			"W":  conv(1),
			"kW": conv(1e3),
			"MW": conv(1e6),
			"GW": conv(1e9),
			"TW": conv(1e12),
		},
	},
	DeviceClassPowerFactor: {
		metric: "power_factor", unit: "%",
		units: map[string]scalarUnit{
			"%": conv(1),
			// unitless power factor is a 0..1 ratio
			"": conv(100),
		},
	},
	DeviceClassPrecipitation: {
		metric: "precipitation", unit: "mm",
		units: map[string]scalarUnit{
			"mm": conv(1),
			"cm": conv(10),
			"in": conv(inch * 1e3),
		},
	},
	DeviceClassPrecipitationIntensity: {
		metric: "precipitation_intensity", unit: "mm/h",
		units: map[string]scalarUnit{
			"mm/h": conv(1),
			"mm/d": conv(1.0 / 24),
			"in/h": conv(inch * 1e3),
			"in/d": conv(inch * 1e3 / 24),
		},
	},
	DeviceClassRadon: {
		metric: "radon", unit: "Bq/m³",
		units: map[string]scalarUnit{
			"Bq/m3": conv(1),
			// 1 pCi/L == 37 Bq/m³
			"pCi/L": conv(37),
		},
	},
	DeviceClassReactiveEnergy: {
		metric: "reactive_energy", unit: "kvarh",
		units: map[string]scalarUnit{
			"varh":  conv(1e-3),
			"kvarh": conv(1),
		},
	},
	DeviceClassReactivePower: {
		metric: "reactive_power", unit: "var",
		units: map[string]scalarUnit{
			"mvar": conv(1e-3),
			"var":  conv(1),
			"kvar": conv(1e3),
		},
	},
	DeviceClassSoundPressure: {
		// dB and dBA are different weightings of the same measurement,
		// not convertible into each other
		metric: "sound_pressure", unit: "dB", unitLabel: "unit",
		units: map[string]scalarUnit{
			"dB":  convTo("dB", 1),
			"dBA": convTo("dBA", 1),
		},
	},
	DeviceClassSpeed: {
		metric: "speed", unit: "m/s",
		units: map[string]scalarUnit{
			"m/s":  conv(1),
			"km/h": conv(1.0 / 3.6),
			"mph":  conv(63360 * inch / 3600),
			"kn":   conv(1852.0 / 3600),
			"ft/s": conv(12 * inch),
			"in/s": conv(inch),
			"in/h": conv(inch / 3600),
			"in/d": conv(inch / 86400),
			"mm/s": conv(1e-3),
			"mm/d": conv(1e-3 / 86400),
		},
	},
	DeviceClassTemperatureDelta: {
		// a difference, so only the scale factor applies, no offset
		metric: "temperature_delta", unit: "K",
		units: map[string]scalarUnit{
			"K":    conv(1),
			"degC": conv(1),
			"degF": conv(5.0 / 9),
		},
	},
	DeviceClassVolume: {
		metric: "volume", unit: "m³",
		units: volumeUnits(),
	},
	DeviceClassVolumeStorage: {
		metric: "volume_storage", unit: "m³",
		units: volumeUnits(),
	},
	DeviceClassWater: {
		metric: "water", unit: "m³",
		units: volumeUnits(),
	},
	DeviceClassVolumeFlowRate: {
		metric: "volume_flow_rate", unit: "m³/h",
		units: map[string]scalarUnit{
			"m3/h":    conv(1),
			"m3/min":  conv(60),
			"m3/s":    conv(3600),
			"ft3/min": conv(foot3 * 60),
			"L/h":     conv(1e-3),
			"L/min":   conv(1e-3 * 60),
			"L/s":     conv(1e-3 * 3600),
			"mL/s":    conv(1e-6 * 3600),
			"gal/d":   conv(gallon / 24),
			"gal/h":   conv(gallon),
			"gal/min": conv(gallon * 60),
		},
	},
	DeviceClassWeight: {
		metric: "weight", unit: "kg",
		units: map[string]scalarUnit{
			"kg": conv(1),
			"g":  conv(1e-3),
			"mg": conv(1e-6),
			"ug": conv(1e-9),
			"oz": conv(0.028349523125),
			"lb": conv(0.45359237),
			"st": conv(6.35029318),
		},
	},
	DeviceClassWindDirection: {
		metric: "wind_direction", unit: "°",
		units: map[string]scalarUnit{
			"deg": conv(1),
			"":    conv(1),
		},
	},
	DeviceClassWindSpeed: {
		metric: "wind_speed", unit: "m/s",
		units: map[string]scalarUnit{
			"m/s":  conv(1),
			"km/h": conv(1.0 / 3.6),
			"mph":  conv(63360 * inch / 3600),
			"kn":   conv(1852.0 / 3600),
			"ft/s": conv(12 * inch),
			// empirical Beaufort scale to wind speed formula
			"Beaufort": {convert: func(b float64) float64 { return 0.836 * math.Pow(b, 1.5) }},
		},
	},
}

// energyUnits is shared by energy and energy_storage, target unit kWh
func energyUnits() map[string]scalarUnit {
	const wsToKWh = 1.0 / 3.6e6 // joule (watt second) to kWh
	return map[string]scalarUnit{
		"J":    conv(wsToKWh),
		"kJ":   conv(1e3 * wsToKWh),
		"MJ":   conv(1e6 * wsToKWh),
		"GJ":   conv(1e9 * wsToKWh),
		"mWh":  conv(1e-6),
		"Wh":   conv(1e-3),
		"kWh":  conv(1),
		"MWh":  conv(1e3),
		"GWh":  conv(1e6),
		"TWh":  conv(1e9),
		"cal":  conv(calTh * wsToKWh),
		"kcal": conv(1e3 * calTh * wsToKWh),
		"Mcal": conv(1e6 * calTh * wsToKWh),
		"Gcal": conv(1e9 * calTh * wsToKWh),
	}
}

// volumeUnits is shared by volume, volume_storage, water and gas, target unit m³
func volumeUnits() map[string]scalarUnit {
	return map[string]scalarUnit{
		"L":    conv(1e-3),
		"mL":   conv(1e-6),
		"gal":  conv(gallon),
		"floz": conv(fluidOz),
		"m3":   conv(1),
		"ft3":  conv(foot3),
		// CCF and MCF are hundred and thousand cubic feet
		"CCF": conv(100 * foot3),
		"MCF": conv(1000 * foot3),
	}
}

// gasUnits is shared by the gas concentration device classes. ppm/ppb can't be
// converted to a mass concentration without knowing the gas molar mass and the
// ambient temperature and pressure, so both dimensions are kept and told apart
// by the "unit" label
func gasUnits() map[string]scalarUnit {
	return map[string]scalarUnit{
		"ppm":   convTo("ppm", 1),
		"ppb":   convTo("ppm", 1e-3),
		"ug/m3": convTo("µg/m³", 1),
		"mg/m3": convTo("µg/m³", 1e3),
	}
}

func init() {
	// build the case insensitive fallback lookup, skipping the units that
	// become ambiguous once lowercased (mW and MW, mHz and MHz, mWh and MWh)
	for _, def := range scalarSensors {
		if def.passthrough {
			continue
		}
		count := map[string]int{}
		for unit := range def.units {
			count[strings.ToLower(unit)]++
		}
		def.lowerUnits = make(map[string]scalarUnit, len(def.units))
		for unit, c := range def.units {
			if l := strings.ToLower(unit); count[l] == 1 {
				def.lowerUnits[l] = c
			}
		}
	}
}
