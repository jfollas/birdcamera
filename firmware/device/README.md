# On-camera boot scripts and settings

Installed in `/config` (writable flash), so they change without reflashing `/system`.

| File here | On the camera |
|---|---|
| `app.sh` | `/config/app.sh`, run at boot by the vendor's rcS |
| `../micrec/out/micrec` | `/config/micrec`: records sound from 1.2 s after boot (`../micrec/build.sh`) |
| `boot.sh` | `/config/boot.sh`: settings import, Wi-Fi, SD card, agent supervisor |
| `birdcam-EXAMPLE.txt` | SD card, template for `birdcam.txt` |
| (not in repo) | `/config/birdcam.conf`: all settings, contains secrets |
| `../agent/out/birdcam-agent` | SD card, `birdcam/bin/birdcam-agent` |

The agent (6 MB) does not fit in `/config`, so it needs the SD card. Wi-Fi and SSH do not.

## Changing settings

1. **Still on the network (planned move):** over SSH, add the new network before moving:
   `sh /config/boot.sh set wifi_ssid_2 "New"`, then `set wifi_pass_2 "..."`, then `reboot`.
2. **Off the network:** put `birdcam.txt` on the SD card (see the example file) and restart. It is
   applied, then deleted. `birdcam-status.txt` on the card reports the outcome without secrets.
3. **No SD card:** connect USB-C to a computer, `telnet 10.55.0.1`, use the `set` commands above.

Order tried: `wifi_ssid`, `wifi_ssid_2`, then the previous `wifi_ssid`. If all fail it keeps retrying.
A new `cloud_url` is refused unless `token` is in the same file, so the old token is never sent
to a different server. `reset = yes` forgets everything first, including the fallback network.

The Anthropic key and R2 bucket are Worker settings. Changing them does not involve the camera.

Tested on the camera 2026-12-22: autostart, SD import, fallback from a wrong network.
Not tested: inserting a card while running, `wifi_ssid_2`, and settings over USB-C.

Logs: `/tmp/birdcam-boot.log`, `/tmp/birdcam-agent.log`.

## Motion sensor (PIR)

`pir = on` makes motion take a photo, at most one per `pir_cooldown_s` seconds.

**Never run `dev_mcu_test --set_piroff`.** After that the sensor claims to be on but reports nothing
until the camera loses all power (USB and battery). A reboot does not fix it. The agent leaves the
sensor on and ignores it when `pir = off`.

The web app's Settings page can change motion photos, sensitivity, the cooldown, clip length and sound. The
camera keeps what it got in `settings.json` next to the spool on the SD card. That file wins over `birdcam.txt`;
delete it to go back.

The sensitivity number runs one way on some of the vendor's models and the other way on others (`dev_app`,
`mcuctrl_convert_pir_sensitivity_to_param`), and this model is not in its list. `agent/cmd/pirlevels` measures it.
It found no difference between 10, 40, 70 and 100 for a person a few feet away, so the page does not show the
sensitivity and it stays at 100. Never go above 100: after 200 the sensor fell silent
while claiming to be on, until `dev_mcu_test --set_piron`. The agent therefore always sends "on".
