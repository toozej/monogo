# sports2messenger

![GitHub go.mod Go version](https://img.shields.io/github/go-mod/go-version/toozej/monogo)
![GitHub Actions CI Workflow Status](https://img.shields.io/github/actions/workflow/status/toozej/monogo/ci.yaml)
![Docker Pulls](https://img.shields.io/docker/pulls/toozej/sports2messenger)
![GitHub Downloads (all assets, all releases)](https://img.shields.io/github/downloads/toozej/monogo/total)

<img src="img/avatar.png" alt="sports2messenger avatar" style="background-color: #FFFFFF;" />

Send sports scores to the apps you can use on a trip. Run
sports2messenger on a computer with internet access, such as a home server.
Your phone only needs a connection that lets the app receive text.
Before you leave, check the list of apps that your flight or travel plan supports.

## Get started

1. Run `make local-build APP=sports2messenger` from the repository root.
2. Copy the example YAML to `apps/sports2messenger/sports2messenger.yaml`.
   [Example configuration](sports2messenger.example.yaml).
3. Set the recipients.
4. Remove the example endpoints and subscriptions you do not use.
5. Export the credentials named in `token_env` or put them in `.env` in the
   working directory.
6. If you use WhatsApp, run `pair-whatsapp` on the host.
7. For WhatsApp, open **Linked devices** on your phone.
8. For WhatsApp, scan the code in the terminal.
9. Start the service with the same configuration and state directory.

```sh
out/sports2messenger --config apps/sports2messenger/sports2messenger.yaml pair-whatsapp
out/sports2messenger --config apps/sports2messenger/sports2messenger.yaml
```

At startup, each subscriber gets a short message with the app version and
a summary of their subscriptions. If delivery fails, the app keeps the
message in its alert queue.

Use `--dry-run --once` to preview the startup message and any due digest.
The preview uses temporary state and sends no messages. Omit `--once` to
preview live alerts as the scores change.

Run `make demo APP=sports2messenger` to preview yesterday's EPL and NCAA
football scores for WhatsApp, Gotify, and Telegram. The demo uses the example
YAML. It requires internet access for ESPN and needs no credentials for the
message services.

## Subscriptions and delivery

Set the subscriptions under each entry in `users`. Add league paths to
`digest_leagues` for a daily summary. Add rules under `live` for individual
alerts. Set `league` in each rule. Add optional `teams` or `games` filters.
Set `events` to choose which alerts to receive.

A rule with no filters follows all games in that league. A rule with both
filters follows games that match either list. If multiple rules match, the app
sends one copy of each alert per endpoint for that user.

| Live event | When it sends |
| --- | --- |
| `start` | A tracked game starts. |
| `period_end` | The feed reports a completed period, half, quarter, or inning. The alert includes the score when the feed supplies it. |
| `final` | A tracked game finishes. |
| `goal` | A soccer or hockey goal appears in the feed. If goal details are incomplete, the alert reports the latest score. |
| `score_change` | A poll observes a score change. This includes score corrections and works for other team sports. |

The default live events are `start`, `period_end`, and `final`. On the first
poll, the app records active and completed games and skips old alerts.
Later polls continue to follow an active game across restarts.

Set `digest_leagues` for a daily report of the previous local calendar day.
The service sends it at or after `digest_time` in the user's `timezone`.
The defaults are `07:00` and `UTC`. Set an IANA time zone such as
`America/Los_Angeles` to use local dates. A day with no games produces no
digest.

### Find leagues, teams, and games on ESPN

**Leagues.** Pick a sport from ESPN's sports catalog. Replace `soccer` in the
league catalog URL to list the leagues for that sport. Read the league slug
after `/leagues/` in an entry's `$ref` URL. For example, use `soccer/eng.1` when
the URL contains `/sports/soccer/leagues/eng.1`.
[Sports catalog](https://sports.core.api.espn.com/v2/sports?limit=100) ·
[Leagues for soccer](https://sports.core.api.espn.com/v2/sports/soccer/leagues?limit=1000)

**Teams.** Open the league's **Teams** page on ESPN to browse team names. For
exact values, open the league's API URL with `/teams` at the end. Find
`sports[].leagues[].teams[].team` in the JSON. Use its `id`, `abbreviation`, or
`displayName` in `teams`. For Arsenal, use `"359"`, `ARS`, or `Arsenal`.
[EPL teams](https://site.api.espn.com/apis/site/v2/sports/soccer/eng.1/teams) ·
[NHL teams](https://site.api.espn.com/apis/site/v2/sports/hockey/nhl/teams) ·
[Teams in NCAA football](https://site.api.espn.com/apis/site/v2/sports/football/college-football/teams?limit=1000)

**Games.** Open the league's **Scores** page on ESPN. Select a game. Copy the
number after `/gameId/` in its URL.

You can also read `events[].id` in the scoreboard JSON. Add `?dates=YYYYMMDD`
to request a specific day. Use `games: ["740908"]` for the Arsenal match in
the example scoreboard.
[EPL scoreboard for April 11, 2026](https://site.api.espn.com/apis/site/v2/sports/soccer/eng.1/scoreboard?dates=20260411)

To look up another league, replace `soccer/eng.1` in the team and scoreboard
URLs with its league path. Quote numeric team and game IDs in YAML. A live rule
checks only games in its `league`. Before you subscribe, check that the
scoreboard returns games with two teams for that league.

| League | Value for `league` or `digest_leagues` |
| --- | --- |
| English Premier League (EPL) | `soccer/eng.1` |
| NHL | `hockey/nhl` |
| NFL | `football/nfl` |
| NBA | `basketball/nba` |
| MLB | `baseball/mlb` |
| NCAA football FBS | `football/college-football` |
| NCAA football FCS | `football/college-football-fcs` |

Use the same path on ESPN, `football/college-football`, for NCAA FBS and FCS.
Set `groups=80` for FBS or `groups=81` for FCS when you open a scoreboard
directly. The app selects the group from the configured league value.
[Scoreboard for FBS](https://site.api.espn.com/apis/site/v2/sports/football/college-football/scoreboard?groups=80) ·
[Scoreboard for FCS](https://site.api.espn.com/apis/site/v2/sports/football/college-football/scoreboard?groups=81)

#### Soccer league and team examples

ESPN uses a league slug such as `eng.1` or `usa.1` in the soccer teams and
scoreboard URLs. Use `soccer/` plus that slug in the app configuration.
[Community reference for the ESPN API](https://gist.github.com/akeaswaran/b48b02f1c94f873c6655e7129910fc3b#soccer)

List the soccer league paths with `curl` and `jq`. The command reads the slug
from each catalog entry. [ESPN catalog for soccer leagues](https://sports.core.api.espn.com/v2/sports/soccer/leagues?limit=1000)

```sh
curl -fsS 'https://sports.core.api.espn.com/v2/sports/soccer/leagues?limit=1000' |
  jq -r '.items[]."$ref" | split("?")[0] | split("/")[-1] | "soccer/" + .'
```

| Competition | League path |
| --- | --- |
| English Premier League | `soccer/eng.1` |
| Major League Soccer | `soccer/usa.1` |
| La Liga | `soccer/esp.1` |
| Bundesliga | `soccer/ger.1` |
| Serie A | `soccer/ita.1` |
| Ligue 1 | `soccer/fra.1` |
| UEFA Champions League | `soccer/uefa.champions` |

Set `league` to the slug you want to look up. The first command shows the
competition name and slug. The second lists each team's ID, abbreviation,
and name. [MLS league details](https://sports.core.api.espn.com/v2/sports/soccer/leagues/usa.1) · [MLS teams](https://site.api.espn.com/apis/site/v2/sports/soccer/usa.1/teams)

```sh
league=usa.1
curl -fsS "https://sports.core.api.espn.com/v2/sports/soccer/leagues/${league}" |
  jq '{name, slug}'
curl -fsS "https://site.api.espn.com/apis/site/v2/sports/soccer/${league}/teams" |
  jq -r '.sports[].leagues[].teams[].team | [.id, .abbreviation, .displayName] | @tsv'
```

For example, the MLS team list shows Seattle Sounders FC with ID `9726` and
abbreviation `SEA`. Add the following fields to one entry under `users` to
receive EPL and MLS digests and live alerts for Seattle.

```yaml
digest_leagues: [soccer/eng.1, soccer/usa.1]
live:
  - league: soccer/usa.1
    teams: ["9726"]
    events: [start, goal, final]
```

### Endpoints

| Endpoint type | Recipient | Credential |
| --- | --- | --- |
| `whatsapp` | International phone number, user JID, or group JID | Linked device via [Whatsmeow](https://github.com/tulir/whatsmeow) |
| `gotify` | Base URL of the Gotify server, for example `https://push.example.org/gotify` | Application token |
| `telegram` | Numeric chat ID | Bot token |
| `discord` | Channel ID | Bot token |
| `slack` | Channel ID | Bot token with permission to post |
| `pushover` | User or group key | Application token |
| `pushbullet` | Device nickname | Access token |
| `webhook` | HTTP or HTTPS URL | URL as supplied by the receiver |

The app uses the notify library for the endpoints other than WhatsApp.
[Notify source code](https://github.com/nikoksr/notify).

For Gotify, the app sends a JSON POST to `/message` with `title`, `message`,
and `priority` fields. Create an application in Gotify. Set the token for that
application in the environment variable that `token_env` names.
[Gotify setup](https://gotify.net/docs/pushmsg).

The generic webhook sends a JSON POST with `subject` and `message` fields.
Use it with a relay for other services.

## Configuration

Later sources override earlier sources. The order is defaults, YAML, `.env`,
process environment, and explicit flags. The app reads `sports2messenger.yaml`
in the working directory if you omit the path. The endpoint and user overrides
replace the complete YAML map or list. They accept JSON or YAML.

| Flag | Environment variable | YAML field |
| --- | --- | --- |
| `--config` | `SPORTS2MESSENGER_CONFIG` | |
| `--poll-interval` | `SPORTS2MESSENGER_POLL_INTERVAL` | `poll_interval` |
| `--api-url` | `SPORTS2MESSENGER_API_URL` | `api_url` |
| `--state-dir` | `SPORTS2MESSENGER_STATE_DIR` | `state_dir` |
| `--endpoints` | `SPORTS2MESSENGER_ENDPOINTS` | `endpoints` |
| `--users` | `SPORTS2MESSENGER_USERS` | `users` |

Keep the state directory private and persistent. It contains the WhatsApp
session, observed scores, and alerts that the app still needs to send.
Run one copy of the service per state directory. The service retries failed
sends for up to 48 hours. A shutdown between a successful send and its next
disk write can cause a duplicate.

## Docker

Run `make docker-build APP=sports2messenger` to build the distroless image.
It includes the CA certificates for HTTPS. Prepare the example YAML and
`.env` in `apps/sports2messenger`. Use an empty `.env` if you have no
credentials to set. Create `.sports2messenger` there. Give user `65532` write
access to that directory and read access to the configuration.

From `apps/sports2messenger`, run these commands:

```sh
docker compose run --rm sports2messenger pair-whatsapp  # When using WhatsApp.
docker compose up -d
```

## Sports data

The default source is [ESPN's public scoreboard feed](https://site.api.espn.com/apis/site/v2/sports/hockey/nhl/scoreboard).
It needs no API key and covers several sports through a common response format.
ESPN does not document this feed, so its format or availability can change.
Subscribers share each league request. The app caches past dates with only
completed games. It requests NHL play details when a watched score increases
and a subscriber wants goals.

TheSportsDB places its live feed on a paid tier. API-Sports caps the free plan
at 100 requests per day per API. SerpApi caps the free plan at 250 searches
per month. Those limits make the services less suitable for minute-by-minute
alerts. [TheSportsDB pricing](https://www.thesportsdb.com/docs_pricing.md),
[SerpApi pricing](https://serpapi.com/pricing).

Delivery time depends on the poll interval, the sports feed, and your messaging
connection. Check an alert on your phone before your trip.
