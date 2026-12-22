# MonoGo on GitHub Pages

The Pages workflow builds an interactive app directory and Go package reference.
It deploys to `https://toozej.github.io/monogo/` after the site checks and Linux and Windows browser tests pass on `main`.
GitHub Pages uses GitHub Actions as its publishing source.

## Build and preview

From the repository root, run these commands:

```sh
make pages-check
python3 -m http.server 8000 --directory out/pages
```

Open `http://localhost:8000/` in a browser. The generated site uses relative URLs.
The browser tests also serve it under `/monogo/` to check the production URL structure.

The generator reads each `apps/<app>/app.yaml` file and its `img/avatar.png`.
Add an avatar to each new app. The generator resizes the avatars for the site.
The `out/pages/` directory contains the generated site. Git ignores this directory.

## Go documentation

`make docs APP=golang-starter` runs `go doc -http`, which uses pkgsite to serve Go documentation.
The [pkgsite command](https://pkg.go.dev/golang.org/x/pkgsite/cmd/pkgsite) also runs an HTTP server.
GitHub Pages serves static files and cannot run either server.

The Pages generator uses Go's standard [`go/doc`](https://pkg.go.dev/go/doc) and
[`go/doc/comment`](https://pkg.go.dev/go/doc/comment) packages to generate HTML at build time.
The generator reads package comments, declarations, and examples from Go source files.
It includes exported and unexported declarations.
It includes app-private packages, shared packages, and platform-specific source packages.
The generator does not compile or run the apps, so it does not require CGO, generated WebAssembly binaries, or application credentials.
Each package page links to its source files on GitHub.

`make docs` remains available for interactive local documentation with pkgsite.

## Test the site

```sh
make pages-check
cd site/tests
npm ci
npx playwright install --with-deps chromium firefox webkit
npm test
```

On macOS and Windows, omit `--with-deps`. The Chrome profile uses installed Google Chrome.
To use Playwright's Chromium for the Chrome profile, set `PLAYWRIGHT_CHROME_CHANNEL=chromium`.
To run selected profiles, set `PAGES_BROWSERS` to a comma-separated list of `chrome`, `firefox`, `webkit`, `android`, and `ios`.

The Pages workflow checks Chrome, Firefox, and WebKit on Linux and Windows.
Run the separate **GitHub Pages macOS (optional)** workflow on demand to test the same browsers on macOS.
The automatic Pages checks and deployment run independently of the macOS workflow.

The Android and iOS profiles emulate a Pixel 7 and an iPhone 13 with Chromium and WebKit.
WebKit tests the Safari engine. The mobile profiles test layout and touch interactions through emulation.

The link checker verifies every generated page, local link, fragment, asset, and repository source path against the checkout.
The checker does not make requests to third-party URLs in Go comments.
