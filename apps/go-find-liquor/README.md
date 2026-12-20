# go-find-liquor (GFL)

![GitHub go.mod Go version](https://img.shields.io/github/go-mod/go-version/toozej/monogo)
![GitHub Actions CI Workflow Status](https://img.shields.io/github/actions/workflow/status/toozej/monogo/ci.yaml)
![Docker Pulls](https://img.shields.io/docker/pulls/toozej/go-find-liquor)
![GitHub Downloads (all assets, all releases)](https://img.shields.io/github/downloads/toozej/monogo/total)

<img src="img/avatar.png" alt="go-find-liquor avatar" style="background-color: #FFFFFF;" />

A notification service for liquor searches in Oregon. It uses [Oregon Liquor Search from OLCC](https://www.oregonliquorsearch.com/), Go, and the [`nikoksr/notify` library](https://github.com/nikoksr/notify).

## Features

- Search the [Oregon Liquor Search](https://www.oregonliquorsearch.com/) for specific liquor items
- Search by product name or item code
- **Multi-user support**: Configure multiple users with individual preferences
- **Notification condensing**: Combine multiple findings into single notifications
- Configurable search radius based on zip code
- Automatic age verification
- Chromium-based searches with automatic pagination
- Random delays between searches
- Multiple notification methods:
  - Gotify (direct API integration)
  - Slack
  - Telegram
  - Discord
  - Pushover
  - Pushbullet
- Configurable search interval
- One-time or continuous search mode
- Backward compatibility with current single-user configurations

## Usage with Docker Compose

GFL uses a Distroless Debian image and a Chromium sidecar. The sidecar runs the
JavaScript that the search form on Oregon Liquor Search requires. The
[`chromedp/headless-shell`](https://github.com/chromedp/docker-headless-shell)
image includes the browser and its system dependencies. The GFL image includes
CA certificates for HTTPS notifications. GFL needs no additional packages in
its image. GFL communicates with the browser through port 9222.

Install Docker Engine with the Compose plugin, or Docker Desktop. Install Git,
Make, and the Go version in the root `go.mod` file to use the build targets.
From the repository root, run these commands.

```bash
cp apps/go-find-liquor/config.example.yaml apps/go-find-liquor/config.yaml
# Edit apps/go-find-liquor/config.yaml
make up APP=go-find-liquor
```

Compose mounts the configuration file as read-only. Set `GFL_CONFIG_FILE` to
mount a configuration file from a different path. The browser port is available
on the Compose network.

## Local installation

Install Git, Make, and the Go version specified in the root `go.mod` file.
Build GFL and create its configuration file.

```bash
git clone https://github.com/toozej/monogo.git
cd monogo
make local-build APP=go-find-liquor
cp apps/go-find-liquor/config.example.yaml apps/go-find-liquor/config.yaml
# Edit apps/go-find-liquor/config.yaml
```

Choose one of the two browser options below. Each option runs the compiled Go
binary on the host.

### Option 1: Install Chromium or Google Chrome

Install a browser with the package manager for your operating system. The
browser package installs its system dependencies. GFL starts the browser in
headless mode (without a visible window). GFL needs no ChromeDriver, Selenium,
Node.js, or Python installation for searches.

**Debian**

```bash
sudo apt update
sudo apt install chromium
```

**Debian or Ubuntu (Google Chrome)**

Download the `.deb` package for your CPU architecture from the
[Google Chrome website](https://www.google.com/chrome/). Install the downloaded
package. For example, on an x86-64 host, run this command from the
download directory.

```bash
sudo apt install ./google-chrome-stable_current_amd64.deb
```

**Fedora**

```bash
sudo dnf install chromium
```

**macOS (Homebrew)**

```bash
brew install --cask google-chrome
```

For other operating systems, install the browser from the
[Google Chrome website](https://www.google.com/chrome/).

Leave `browser_url` unset in the configuration file. From the repository root,
run one search with the local browser.

```bash
unset GFL_BROWSER_URL
./out/go-find-liquor --config apps/go-find-liquor/config.yaml --once
```

### Option 2: Run Chromium with Docker

Install Docker Engine or Docker Desktop. Start the same browser image that
Compose uses. Publish port 9222 on the host loopback address only because the
browser control interface gives clients full access to the browser.

```bash
docker run --detach --rm --init --name go-find-liquor-browser \
  --publish 127.0.0.1:9222:9222 \
  chromedp/headless-shell:stable
```

Wait for the browser to start. If you have curl, check that this
command returns browser version information in JSON format.

```bash
curl --fail http://127.0.0.1:9222/json/version
```

Set the browser address and run the compiled Go binary from the repository root.

```bash
export GFL_BROWSER_URL=http://127.0.0.1:9222
./out/go-find-liquor --config apps/go-find-liquor/config.yaml --once
```

Remove `--once` to run searches continuously. Keep the browser container active
while GFL runs. Stop it when you finish.

```bash
docker stop go-find-liquor-browser
unset GFL_BROWSER_URL
```

## Multi-User Setup

GFL supports multiple users with individual search preferences. This is useful for:

- **Shared installations**: Multiple people with the same GFL instance
- **Different search areas**: Users in different zip codes
- **Varied notification preferences**: Some users want individual notifications, others prefer condensed
- **Different liquor interests**: Each user can search for their preferred items

### Configure Multiple Users

1. **Copy the example configuration** from the repository root:
   ```bash
   cp apps/go-find-liquor/config.example.yaml apps/go-find-liquor/config.yaml
   ```

2. **Edit the configuration** to add your users:
   ```yaml
   # Global settings (shared by all users)
   interval: 6h
   verbose: true
   
   # Individual user configurations
   users:
     - name: "alice"
       items: ["Blanton's", "Eagle Rare"]
       zipcode: "97201"
       distance: 15
       notifications:
         - type: gotify
           condense: false
           credential:
             token: "ALICE_TOKEN"
     
     - name: "bob"
       items: ["Buffalo Trace", "Weller"]
       zipcode: "97210"
       distance: 10
       notifications:
         - type: slack
           condense: true
           credential:
             token: "BOB_TOKEN"
             channel_id: "BOB_CHANNEL"
   ```

3. **Run GFL**: The application will automatically manage searches for all configured users

### Migration from Single-User

If you have a current single-user configuration, GFL will automatically migrate it:

- Your current settings become a user named "default"
- GFL preserves all functionality
- You can add additional users to the same config file
- No manual migration required

## Configuration

GFL supports both single-user and multi-user configurations. You can configure it with a YAML configuration file, environment variables, or command-line flags.

### Browser configuration

OLCC requires JavaScript to submit searches. GFL uses Chromium to submit the
search form and read the results.

- For local searches, GFL starts a local Chromium or Google Chrome process.
- For remote searches, set `browser_url` in the configuration file or set
  `GFL_BROWSER_URL` in the environment. The environment variable takes priority.
- Compose sets `GFL_BROWSER_URL=http://browser:9222` automatically.

Remove the deprecated `flaresolverr_url` setting from the configuration.
Remove `GFL_FLARESOLVERR_URL` from the environment. Replace the FlareSolverr
service with the Chromium sidecar in custom Compose configurations.

GFL supports search radii from 1 to 60 miles.
GFL selects the next largest radius and filters the results to the distance
in the user's configuration. GFL reads multiple result pages when necessary.

### Multi-User Configuration

GFL now supports multiple users with individual search preferences and shares global settings like search intervals and log output configuration.

#### Configuration Structure

- **Global Settings**: Apply to all users (interval, verbose log output, user agent)
- **User-Specific Settings**: Each user has their own items, location, and notification preferences
- **Notification Condensing**: Configure each notification method to send individual notifications or condense multiple findings into a single message

#### Configuration File

Create a `config.yaml` file in the working directory or specify its path with `--config`.

```bash
cp apps/go-find-liquor/config.example.yaml apps/go-find-liquor/config.yaml
# Edit apps/go-find-liquor/config.yaml to add users and notification settings
```

#### Multi-User Example

```yaml
# Global settings
interval: 6h
verbose: true

# Multiple users with different preferences
users:
  - name: "alice"
    items:
      - "Blanton's"
      - "W.L. Weller Special Reserve"
    zipcode: "97201"
    distance: 15
    notifications:
      - type: gotify
        endpoint: "https://gotify.example.com"
        condense: false  # Individual notifications
        credential:
          token: "ALICE_GOTIFY_TOKEN"
  
  - name: "bob"
    items:
      - "Eagle Rare"
      - "Buffalo Trace"
    zipcode: "97210"
    distance: 10
    notifications:
      - type: slack
        condense: true  # Condensed notifications
        credential:
          token: "BOB_SLACK_TOKEN"
          channel_id: "BOB_SLACK_CHANNEL"
```

### Single-User Configuration (Legacy Support)

GFL maintains backward compatibility with current single-user configurations. If you have a current config, GFL automatically migrates it to the multi-user format with a user named `default`.

### Environment Variables

GFL supports environment variables with the `GFL_` prefix for backward compatibility:

```bash
export GFL_ITEMS="Blanton's,Eagle Rare,Buffalo Trace"
export GFL_ZIPCODE="97201"
export GFL_DISTANCE="15"
export GFL_INTERVAL="6h"
```

**Note**: Environment variables will create a single user configuration and are primarily for backward compatibility.

### Command-Line Flags

Set the basic options with command-line flags:

```bash
# Run in debug mode
./out/go-find-liquor -d

# Use a specific config file (overrides default config.yaml)
./out/go-find-liquor -c /path/to/config.yaml

# Run search once and exit
./out/go-find-liquor -o
```

### Condense Notifications

Each notification method supports a `condense` option:

- **`condense: false`** (default): Send separate notifications for each liquor item found
- **`condense: true`**: Combine all liquor findings from a single search run into one notification

Example condensed notification:
```
🥃 Liquor Found (3 items):
• Blanton's - Store A (5 miles)
• Eagle Rare - Store B (8 miles)  
• Buffalo Trace - Store C (12 miles)
```

### Configuration Migration

When you upgrade from a single-user configuration, GFL automatically performs these steps:

1. Detect the legacy format
2. Create a new user named "default" with your current settings
3. Preserve all functionality and enable multi-user capabilities
4. Log the migration process for your awareness

You can then manually edit your config to add additional users or rename the default user.

## Usage Examples

### Run a single search and exit

```bash
./out/go-find-liquor --config apps/go-find-liquor/config.yaml --once
```

### Run continuously with the default interval

```bash
./out/go-find-liquor --config apps/go-find-liquor/config.yaml
```

### Run with a specific config file

```bash
./out/go-find-liquor --config /path/to/config.yaml
```

### View version information

```bash
./out/go-find-liquor version
```

### Generate man pages

```bash
./out/go-find-liquor man --dir /usr/local/share/man/man1
```

## Tests

From the repository root, run the standard tests with Make.

```bash
make test APP=go-find-liquor
make docker-test APP=go-find-liquor
```

To run the live search tests, first select one of the local browser options
above. For the Docker browser option, start the container and set
`GFL_BROWSER_URL` before you run these tests.

```bash
go test -tags=e2e -v ./apps/go-find-liquor/internal/search
```

## Notification Types

GFL supports multiple notification methods. Each notification method supports `condense`, which controls whether the method combines multiple findings into a single message.

### Gotify

```yaml
notifications:
  - type: gotify
    endpoint: "https://gotify.example.com"
    condense: false  # Send individual notifications (default)
    credential:
      token: "YOUR_GOTIFY_TOKEN"
```

The application also sends error-level log messages to every configured Gotify target. This uses the same endpoint and token as the finding notifications;
other notification providers receive findings and heartbeats only.

### Slack

```yaml
notifications:
  - type: slack
    condense: true  # Combine multiple findings into one message
    credential:
      token: "YOUR_SLACK_TOKEN"
      channel_id: "C0123456789"
```

### Telegram

```yaml
notifications:
  - type: telegram
    condense: false
    credential:
      token: "YOUR_TELEGRAM_BOT_TOKEN"
      chat_id: "YOUR_CHAT_ID"
```

### Discord

```yaml
notifications:
  - type: discord
    condense: true
    credential:
      token: "YOUR_DISCORD_BOT_TOKEN"
      channel_id: "123456789012345678"
```

### Pushover

```yaml
notifications:
  - type: pushover
    condense: false
    credential:
      token: "YOUR_PUSHOVER_TOKEN"
      recipient_id: "XXXXXXXXXXXXX"
```

### Pushbullet

```yaml
notifications:
  - type: pushbullet
    condense: true
    credential:
      token: "YOUR_PUSHBULLET_TOKEN"
      device_nickname: "XXXXXXXXXXXXX"
```

### Notification Behavior

- **Individual Notifications** (`condense: false`): Each liquor item found generates a separate notification
- **Condensed Notifications** (`condense: true`): GFL combines all liquor items from one search run into one notification that lists every item

## Background

I built go-find-liquor, or GFL, because some liquors are increasingly difficult to find in Oregon stores.
Reasons include short supply, mismanagement, and antiquated technology.
GFL helps you find the right bottle.
Its alternative name is "good-fucking-luck", as in good luck with those rare bottles ;).

## changes required to update golang version
- `make update-golang-version`
