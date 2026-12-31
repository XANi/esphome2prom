# Changelog

## v0.2.0 (2026-12-31)

Exports generic `%` sensors, `number` and `climate` entities, and stops rounding values.

### In this release
- Sensors with unit `%` and no device class are exported as `percent`.
- `number` entities (PID gains, setpoints) are exported as `number`, with their unit in a `unit` label if they have one.
- `climate` entities (thermostats) export their current and target temperature as `climate_current_temperature` and `climate_target_temperature`, in °C.
- °F temperatures are no longer rounded to 0.1 after conversion to °C.

### Upgrading from v0.1.x
#### Added
- `charge` (Ah/mAh sensors without a device class), `percent`, `number`, `climate_current_temperature` and `climate_target_temperature` metrics.

#### Changed
- All options, including `prometheus_write_url`, can be set from the config file alone.
- Values are passed on unrounded.

## v0.1.1 (2026-12-07)

Exports Ah/mAh sensors and makes every option settable from the config file.

### Fixed
- Ah/mAh sensors without a device class are now exported as `charge` instead of being dropped.
- All options, including `prometheus_write_url`, can now be set from the config file alone.

## v0.1.0 (2026-12-07)

Support for every numeric Home Assistant sensor type, a much sturdier MQTT connection, and cleanup of removed sensors.

### Added
- All numeric [Home Assistant sensor device classes](https://www.home-assistant.io/integrations/sensor/#device-class) are now exported (previously only `temperature`). Values are converted to one unit per class (°C, hPa, kWh, m³/h, ...); see the table under "Supported sensor types" in the README for the metric name and unit of each.
  - Classes whose units can't be converted into each other (ppm vs µg/m³ gases, dB vs dBA, `signal_strength`, VOCs) report the unit in a `unit` label; `monetary` reports the ISO 4217 code in a `currency` label.
  - Particulate sensors (`pm1`, `pm25`, `pm4`, `pm10`) and `aqi` go to a single `air_quality` metric with a `unit` label.
  - A sensor reporting an unrecognized unit is logged and its value passed through unconverted, not dropped.
- Removed sensors are cleaned up without a restart: an empty discovery config (what `esphome clean-mqtt` or `mosquitto_pub -r -n -t homeassistant/sensor/<node>/<object>/config` sends) unregisters the sensor, and a changed discovery config (new state topic or device class) replaces the old registration. See "Removing stale sensors" in the README.
- Nodes whose name starts with `ignoreme` (e.g. `ignoreme-weather`) are ignored, so a new ESPHome node can be tested without its metrics being sent.
- `--use-retained-state` / `USE_RETAINED_STATE` to process retained sensor state messages (see Changed).
- `--config` / `-c` to load settings from a YAML file; it is created with defaults if it doesn't exist. Values in the file override flags.
- Releases on Forgejo now include static Linux binaries for amd64, arm and arm64, plus `SHA256SUMS`.

### Changed
- **Retained state messages are ignored by default.** The broker replays the last retained value of every sensor it has ever seen on each (re)connect, including removed or offline ones, and those values were written with the current timestamp, so stale data looked fresh. After a restart, a sensor now shows up once it publishes its next reading. Use `--use-retained-state` for the old behavior.
- MQTT connection handling:
  - Each instance uses a random client ID, so running a second instance no longer kicks the first off the broker.
  - The initial connection is retried every 30 s instead of crashing.
  - Subscriptions are re-established after a reconnect.
  - Keepalive is relaxed (20 s keepalive, 10 s ping timeout) so a slow broker doesn't cause disconnects.
  - If the connection stays down for about 3 minutes, the process exits so the service manager can restart it (the shipped `esphome2prom.service` uses `Restart=always`).
- Logging: colored log levels only when writing to a terminal. Timestamps are dropped when running directly under systemd (parent PID 1), no longer based on `JOURNAL_STREAM`.
- Building from source: `make release` builds static `esphome2prom.amd64`, `.arm` and `.arm64`. `make arm` now builds only the arm binary; use `make arm64` for arm64.

### Removed
- The implicit config file lookup (`$HOME/.config/my/cnf.yaml`, `./cfg/config.yaml`, `/etc/my/cnf.yaml`). Those files were read but had no effect; use `--config` instead.
