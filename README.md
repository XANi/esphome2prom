# esphome2prom

esphome2prom listens to ESPHome MQTT discovery and sensor topics, converts ESPHome sensor payloads into Prometheus-style metrics and forwards them to a Prometheus remote write endpoint (with optional local `/prometheus/metrics` endpoint for scraping) 

## Features

### Supported sensor types

All numeric [Home Assistant sensor device classes](https://www.home-assistant.io/integrations/sensor/#device-class)
are handled. Values are converted to the unit in the table below - either the SI
unit, or the unit commonly used in Europe where that is the one people actually
read (hPa instead of Pa, kWh instead of J, m³/h instead of m³/s).

| device class | metric | unit |
| --- | --- | --- |
| `absolute_humidity` | `absolute_humidity` | g/m³ |
| `apparent_power` | `apparent_power` | VA |
| `aqi` | `air_quality` | as reported, in `unit` label |
| `area` | `area` | m² |
| `atmospheric_pressure`, `pressure` | `pressure` | hPa |
| `battery` | `battery` | % |
| `blood_glucose_concentration` | `blood_glucose` | mmol/L |
| `carbon_dioxide` | `co2` | ppm |
| (none, unit `Ah`/`mAh`) | `charge` | Ah |
| (none, unit `%`) | `percent` | % |
| (any `number` entity) | `number` | as reported, in `unit` label if set |
| (`climate` entity) | `climate_current_temperature`, `climate_target_temperature` | °C |
| `carbon_monoxide` | `carbon_monoxide` | ppm or µg/m³, in `unit` label |
| `conductivity` | `conductivity` | µS/cm |
| `current` | `current` | A |
| `data_rate` | `data_rate` | bit/s |
| `data_size` | `data_size` | B |
| `date` | `date` | unix epoch seconds |
| `distance` | `distance` | m |
| `duration` | `duration` | s |
| `energy` | `energy` | kWh |
| `energy_distance` | `energy_distance` | kWh/100km |
| `energy_storage` | `energy_storage` | kWh |
| `frequency` | `frequency` | Hz |
| `gas` | `gas` | m³ |
| `humidity` | `humidity` | % |
| `illuminance` | `illuminance` | lx |
| `irradiance` | `irradiance` | W/m² |
| `moisture` | `moisture` | % |
| `monetary` | `monetary` | as reported, in `currency` label |
| `nitrogen_dioxide` | `nitrogen_dioxide` | ppm or µg/m³, in `unit` label |
| `nitrogen_monoxide` | `nitrogen_monoxide` | ppm or µg/m³, in `unit` label |
| `nitrous_oxide` | `nitrous_oxide` | ppm or µg/m³, in `unit` label |
| `ozone` | `ozone` | ppm or µg/m³, in `unit` label |
| `ph` | `ph` | pH |
| `pm1`, `pm25`, `pm4`, `pm10` | `air_quality` | as reported, in `unit` label |
| `power` | `power` | W |
| `power_factor` | `power_factor` | % |
| `precipitation` | `precipitation` | mm |
| `precipitation_intensity` | `precipitation_intensity` | mm/h |
| `radon` | `radon` | Bq/m³ |
| `reactive_energy` | `reactive_energy` | kvarh |
| `reactive_power` | `reactive_power` | var |
| `signal_strength` | `signal_strength` | dB or dBm, in `unit` label |
| `sound_pressure` | `sound_pressure` | dB or dBA, in `unit` label |
| `speed` | `speed` | m/s |
| `sulphur_dioxide` | `sulphur_dioxide` | ppm or µg/m³, in `unit` label |
| `temperature` | `temperature` | °C |
| `temperature_delta` | `temperature_delta` | K |
| `timestamp` | `timestamp` | unix epoch seconds |
| `uptime` | `uptime` | unix epoch seconds of boot time |
| `volatile_organic_compounds` | `voc` | µg/m³, in `unit` label |
| `volatile_organic_compounds_parts` | `voc` | ppm, in `unit` label |
| `voltage` | `voltage` | V |
| `volume` | `volume` | m³ |
| `volume_flow_rate` | `volume_flow_rate` | m³/h |
| `volume_storage` | `volume_storage` | m³ |
| `water` | `water` | m³ |
| `weight` | `weight` | kg |
| `wind_direction` | `wind_direction` | ° |
| `wind_speed` | `wind_speed` | m/s |

Notes:

- Device classes that mix dimensions we can't convert between report the unit as
  a label instead. ppm and µg/m³ need the gas molar mass plus ambient
  temperature and pressure to relate, dB/dBA are different weightings of the
  same measurement, and currencies have no fixed exchange rate. `monetary` uses
  a `currency` label holding the ISO 4217 code, the rest use `unit`.
- `enum` carries non-numeric state and is ignored.
- Home Assistant has no device class for electric charge, so ESPHome sends `Ah`/`mAh`
  sensors (battery monitors, coulomb counters) without one. They are recognized by unit
  and exported as `charge`. Likewise generic percentages (PID error/output, valve position)
  with unit `%` and no device class are exported as `percent`. Any other sensor without a
  device class is logged and ignored.
- `number` entities (values settable from Home Assistant, like PID gains or
  setpoints) all go into the `number` metric, whatever their device class, so a
  temperature setpoint doesn't end up in `temperature`. Their `min`/`max`/`step`
  are ignored.
- `climate` entities (thermostats) export their current and target
  temperature. Modes, action and the `min_temp`/`max_temp` limits are ignored.
- Set `device_class: aqi` on an esphome sensor if you also want the `count` of
  every particle.
- An unrecognized unit is logged and the value is passed through unconverted
  rather than dropped.

Most device classes go through the conversion table in `queue/s_scalar_units.go`,
which is where you change a target unit or add a unit an esphome sensor reports.
Device classes needing more than a unit conversion get their own `queue/s_*.go`
file and a case in the switch in `queue/queue.go`.

## How it works 

- The daemon connects to an MQTT broker and subscribes to Home Assistant/ESPHome discovery topic (by default `homeassistant/#`) and common paths used for sensor data:
  - `+/sensor/+/state`
  - `+/number/+/state`
  - `+/climate/+/+/state`
- Sensor messages are converted metric units, enriched with configured labels, and pushed to a write queue that forwards metrics to the configured Prometheus remote write endpoint.


## Build

`make` / `make static`

standard go build method should work but it will not embed the app version var


## Run

`MQTT_ADDR="tcp://mqtt:mqtt@example.com:1883" PROMETHEUS_WRITE_URL=http://example.com:8480/insert/999:0/prometheus/api/v1/write ./esphome2prom`

There is a [SystemD unit](esphome2prom.service) available in the repo

Flags

- --mqtt-addr         MQTT broker address (default `127.0.0.1:1883`)  
  or env var `MQTT_ADDR`  

- --listen-addr       HTTP listen address for the web UI (default `127.0.0.1:3001`)  
  or env var `LISTEN_ADDR`.
  That will start the http listener. 

- --prometheus-write-url  Prometheus remote-write endpoint  
  or env var `PROMETHEUS_WRITE_URL`

- --prefix            Prefix added to every metric name

- --config, -c        YAML config file, see [Configuration file](#configuration-file)

- --pprof-addr        If set, starts pprof on the provided address (e.g. `127.0.0.1:6060`)

- --use-retained-state  Use retained sensor state messages (default `false`)
  or env var `USE_RETAINED_STATE`.
  ESPHome retains sensor state, so on every MQTT (re)connect the broker replays the last value of every sensor it ever saw,
  including removed or offline ones. Those values get the current timestamp, so with `--use-retained-state`
  stale data shows up in Prometheus looking fresh.

- --extra-labels      Comma-separated `key=value` pairs (or use the equivalent env/flag mapping) that will be added to every metric. By default includes the host name.

- --debug, -d         Enable debug logging

`--mqtt-addr` and one of `--prometheus-write-url`/`--listen-addr` are required, either as flags or in the config file.

Example:
```
./esphome2prom \
    --mqtt-addr tcp://user:pass@mqtt.example.local:1883 \
    --prometheus-write-url https://prometheus-remote-write.example/api/v1/write \
    --extra-labels location=home,site=livingroom \
    --debug
```
or with environment variables:

export MQTT_ADDR="tcp://user:pass@mqtt.example.local:1883"
export PROMETHEUS_WRITE_URL="https://prometheus-remote-write.example/api/v1/write"
./esphome2prom --listen-addr 0.0.0.0:3001

## Configuration file

Every flag can also be set in a YAML file passed with `--config`. If the file does not exist, it is created
with example values. Keys present in the file override flags and environment variables.

```yaml
address: 127.0.0.1:3001          # --listen-addr
mqtt_address: tcp://user:pass@mqtt.example.local:1883   # --mqtt-addr
prometheus_write_url: https://prometheus-remote-write.example/api/v1/write  # --prometheus-write-url
prometheus_prefix: ""            # --prefix
debug: false                     # --debug
pprof_address: ""                # --pprof-addr
use_retained_state: false        # --use-retained-state
extra_labels:                    # --extra-labels
  host: myhost
  location: home
```

## Metrics

- nodes with names starting with `ignoreme` (e.g. `ignoreme-weather`) will be ignored. This is so new esphome node can be tested before metrics are being sent 
- Metrics are emitted as simple Prometheus metrics (name, labels, value, timestamp) via the configured remote-write URL.
- Values are converted to the unit listed in [Supported sensor types](#supported-sensor-types). Metric names and label keys follow simple conventions (device, sensor name, plus any `extra-labels` provided).

## Removing stale sensors

ESPHome publishes discovery configs (`homeassistant/<component>/<node>/<object>/config`) as retained messages and
never clears them. Removing or renaming a sensor in the ESPHome YAML leaves the old config on the broker,
so both Home Assistant and esphome2prom keep seeing the sensor.

To clear them, after removing or renaming sensors run:

```
esphome clean-mqtt <node>.yaml
```

That removes every retained message under `homeassistant/+/<node>/#`. The node publishes its current discovery again
when it reconnects. To remove a single sensor, publish an empty retained message to its config topic:

```
mosquitto_pub -r -n -t homeassistant/sensor/<node>/<object>/config
```

esphome2prom drops a sensor as soon as it receives an empty config for it, no restart needed.
It also drops the old sensor when a discovery config changes its state topic.

## Development / Local web assets

The binary embeds the `static` and `templates` directories. If you have local `./static` and `./templates` directories when starting the binary, the program will prefer local files — useful for developing the web frontend without rebuilding the binary.

## Logging & Debugging

- Uses `zap` for structured logging. Add `--debug` to enable development logging and stack traces.
- Optional pprof: pass `--pprof-addr` to enable the Go pprof HTTP server for profiling.
- The program logs discovery and sensor registration events to help debugging MQTT topics and payloads.

## Example systemd unit

Example unit for running on Linux:

```ini
[Unit]
Description=esphome2prom
After=network.target

[Service]
User=esphome
Group=esphome
Environment="MQTT_ADDR=tcp://user:pass@127.0.0.1:1883"
Environment="PROMETHEUS_WRITE_URL=https://prometheus-remote-write.example/api/v1/write"
ExecStart=/opt/esphome2prom/esphome2prom --listen-addr 0.0.0.0:3001
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

## Troubleshooting

- No metrics appear:
    - Ensure `PROMETHEUS_WRITE_URL` is set and reachable.
    - Check logs for registration of sensors and errors from `promwriter`.
    - Verify MQTT connectivity and credentials; you can test with mosquitto_sub/publish.

- Sensors not detected:
    - The app listens for Home Assistant discovery messages. Confirm ESPHome devices publish discovery to `homeassistant/...`.
    - Check MQTT topics with a subscriber (e.g., `mosquitto_sub -t "#" -v`).

## Contributing

- Bug reports and PRs welcome.
- Unit tests: there is a placeholder test file. Add tests under `..._test.go` files and run `go test ./...`.

## License

(Choose and include a license for the repository — e.g. MIT, Apache-2.0 — before publishing.)

---
I reviewed the code (main, queue, sensor, web, Makefile) to capture runtime flags, environment variables, and build steps and used that to create this README. If you'd like, I can open a branch and create a PR that adds this README (and optionally a LICENSE), or expand the README with example MQTT payloads, example prometheus metric payloads, or a Dockerfile.