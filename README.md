# earthquake-notifier

Polls the [USGS Earthquake API](https://earthquake.usgs.gov/fdsnws/event/1/) and sends alerts when earthquakes occur within a configurable radius of a watch point.

## Features

- Geographic watch area (latitude, longitude, radius in km)
- Minimum magnitude filter
- Multiple notification backends: Discord, generic webhook, or log-only
- Deduplication with persistent state (no repeat alerts for the same event)
- Re-notifies when magnitude changes by 0.2 or more
- Ignores events older than `MAX_EVENT_AGE` (including USGS edits to old records)
- Batches multiple events from one check into a single message
- Philippines hazard map: earthquakes, cyclones, floods, volcanoes, and tsunami alerts
- Discord also reports a new cyclone in the Philippine area, and an orange or red flood, volcano, or tsunami alert
- Docker image published to GHCR on push to `main`

## Quick start

### Local

```bash
cp .env.example .env
# Edit .env with your watch area and notification settings

go run .
```

### Docker

```bash
docker build -t earthquake-notifier .
docker run -d --name earthquake-notifier \
  --env-file .env \
  -v earthquake-notifier-data:/data \
  earthquake-notifier
```

Pre-built image:

```bash
docker run -d --name earthquake-notifier \
  --env-file .env \
  -v earthquake-notifier-data:/data \
  ghcr.io/ardean/earthquake-notifier:latest
```

Mount `/data` (or set `STATE_FILE`) so seen-event state survives restarts.

## Configuration

All settings are read from environment variables. See `.env.example` for a template.

| Variable | Required | Default | Description |
|---|---|---|---|
| `NOTIFY_METHODS` | No | `discord` | Comma-separated list: `discord`, `webhook`, `log` |
| `DISCORD_TOKEN` | If using discord | — | Discord bot token |
| `DISCORD_CHANNEL_ID` | If using discord | — | Channel ID to post messages to |
| `WEBHOOK_URL` | If using webhook | — | URL for generic HTTP POST notifications |
| `WATCH_LATITUDE` | Yes | — | Watch point latitude (-90 to 90) |
| `WATCH_LONGITUDE` | Yes | — | Watch point longitude (-180 to 180) |
| `WATCH_RADIUS_KM` | Yes | — | Alert radius in kilometres |
| `MIN_MAGNITUDE` | No | `3.0` | Minimum magnitude to alert on |
| `MAX_EVENT_AGE` | No | `7d` | Skip notifications for events whose occurrence time is older than this (`0` disables) |
| `CHECK_INTERVAL` | No | `2m` | How often to poll USGS (Go duration, e.g. `30s`, `5m`) |
| `LOOKBACK` | No | `24h` | On first run, how far back to fetch events |
| `NOTIFY_STARTUP_SHUTDOWN` | No | `true` | Send messages when the watcher starts/stops |
| `STATE_FILE` | No | `data/seen_events.json` | Path to persisted seen-event state |
| `SERVER_HOSTNAME` | No | system hostname | Prefix added to notification messages |
| `MAP_ADDR` | No | `:8080` | HTTP address for the Philippines map. `off` disables it |
| `MAP_PUBLIC_URL` | No | — | Link included in the startup message, for example `https://hazards.sattler.haus` |
| `MAP_MIN_MAGNITUDE` | No | `3.0` | Smallest earthquake drawn on the map. Discord still uses `MIN_MAGNITUDE` |
| `MAP_LOOKBACK` | No | `168h` | How much earthquake history the map shows |
| `MAP_REFRESH` | No | `5m` | How often the map refreshes cyclones and other hazards |
| `HAZARD_STATE_FILE` | No | next to `STATE_FILE` | Seen cyclone and alert ids, so a restart does not repeat them |

## Map

Open `http://<host>:8080`. The map is centered on the Philippines.

- Earthquakes come from USGS, for the whole country plus the Discord watch circle, at `MAP_MIN_MAGNITUDE`.
- Cyclones, floods, volcano eruptions, and tsunami alerts come from [GDACS](https://www.gdacs.org/). Cyclone tracks include the wind swath and the uncertainty cone when GDACS publishes them.
- Volcano pins are summit locations. A pin is not an alert level. A GDACS eruption is a separate marker.
- The home circle is the existing Discord earthquake watch (`WATCH_*`, `MIN_MAGNITUDE`).

Discord still sends earthquakes inside that circle. It also sends a message when a cyclone enters the Philippine area, when a cyclone's GDACS alert gets worse, and when a flood, volcano, or tsunami alert is orange or red. The first start reports orange and red alerts already in progress and stays quiet about anything already green.

## Discord setup

1. Create an application at [Discord Developer Portal](https://discord.com/developers/applications)
2. Add a bot and copy the token → `DISCORD_TOKEN`
3. Enable **Message Content Intent** under Bot settings
4. Invite the bot to your server with permission to send messages in the target channel
5. Enable Developer Mode in Discord, right-click the channel → Copy Channel ID → `DISCORD_CHANNEL_ID`

## How it works

On each check, the app fetches earthquakes updated since the previous check (or since `LOOKBACK` ago on the first run). Events within the watch radius and above `MIN_MAGNITUDE` whose occurrence time is within `MAX_EVENT_AGE` trigger a notification when first seen. If USGS revises the magnitude by 0.2 or more, a follow-up alert is sent (also subject to `MAX_EVENT_AGE`). Older events are still tracked so repeated edits do not keep surfacing.

Multiple events from the same check are combined into one message (sorted by magnitude, largest first). Very long lists are split across messages to stay within Discord's 2000-character limit.

Seen events are stored in `STATE_FILE` and pruned after 30 days.
