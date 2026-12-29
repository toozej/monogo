const assert = require('node:assert/strict');
const { after, before, test } = require('node:test');
const fs = require('node:fs/promises');
const http = require('node:http');
const path = require('node:path');
const { chromium, firefox, webkit, devices } = require('playwright');

const repo = path.resolve(__dirname, '../..');
const root = path.resolve(process.env.PAGES_DIR || path.join(repo, 'out/pages'));
const types = { '.html': 'text/html; charset=utf-8', '.css': 'text/css', '.js': 'application/javascript', '.png': 'image/png' };
let server;
let origin;
let appNames;

// Serve the artifact under its production path, including nested doc routes.
before(async () => {
  appNames = (await fs.readdir(path.join(repo, 'apps'), { withFileTypes: true }))
    .filter(entry => entry.isDirectory())
    .map(entry => entry.name);
  appNames = (await Promise.all(appNames.map(async name => {
    try { await fs.access(path.join(repo, 'apps', name, 'app.yaml')); return name; }
    catch { return null; }
  }))).filter(Boolean).sort();
  server = http.createServer(async (request, response) => {
    try {
      const pathname = decodeURIComponent(new URL(request.url, 'http://localhost').pathname);
      if (!pathname.startsWith('/monogo/')) throw new Error('Invalid prefix');
      const relative = pathname.slice('/monogo/'.length);
      const filename = path.resolve(root, pathname.endsWith('/') ? relative + 'index.html' : relative);
      if (!filename.startsWith(root + path.sep)) throw new Error('Invalid path');
      const data = await fs.readFile(filename);
      response.writeHead(200, { 'Content-Type': types[path.extname(filename)] || 'application/octet-stream' });
      response.end(data);
    } catch {
      response.writeHead(404);
      response.end('Not found');
    }
  });
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  origin = `http://127.0.0.1:${server.address().port}/monogo/`;
});
after(() => server && new Promise(resolve => server.close(resolve)));

const profiles = {
  chrome: { engine: chromium, launch: { channel: process.env.PLAYWRIGHT_CHROME_CHANNEL || 'chrome' }, options: { viewport: { width: 1440, height: 900 } } },
  firefox: { engine: firefox, options: { viewport: { width: 1280, height: 800 } } },
  webkit: { engine: webkit, options: { viewport: { width: 1440, height: 900 } } },
  android: { engine: chromium, options: devices['Pixel 7'] },
  ios: { engine: webkit, options: devices['iPhone 13'] },
};
const selected = (process.env.PAGES_BROWSERS || Object.keys(profiles).join(',')).split(',');

async function noOverflow(page) {
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), true, 'Page has unwanted horizontal overflow');
}

async function centered(page, id) {
  await page.waitForFunction(expected => {
    const carousel = document.getElementById('carousel');
    const slide = document.getElementById(expected);
    const middle = carousel.scrollLeft + carousel.clientWidth / 2;
    return slide.classList.contains('is-active') && Math.abs(slide.offsetLeft + slide.offsetWidth / 2 - middle) < 3;
  }, id);
}

for (const name of selected) {
  const profile = profiles[name];
  assert.ok(profile, `Unknown browser profile ${name}`);
  test(`${name}: carousel, links, docs, keyboard and responsive layout`, { timeout: 120_000 }, async () => {
    const browser = await profile.engine.launch(profile.launch);
    try {
      const page = await browser.newPage({ ...profile.options, reducedMotion: 'reduce' });
      const failures = [];
      page.on('pageerror', error => failures.push(error.message));
      page.on('response', response => { if (response.url().startsWith(origin) && response.status() >= 400) failures.push(response.url()); });
      assert.equal((await page.goto(origin)).status(), 200);
      await noOverflow(page);
      const ids = await page.locator('.app-slide').evaluateAll(slides => slides.map(slide => slide.id));
      assert.deepEqual(ids.map(id => id.slice(4)).sort(), appNames);
      const initial = ids.indexOf('app-golang-starter');
      await centered(page, ids[initial]);

      // Each app has working artwork plus both navigation links.
      await page.locator('.app-slide img').evaluateAll(images => images.forEach(image => { image.loading = 'eager'; }));
      await page.waitForFunction(() => Array.from(document.querySelectorAll('.app-slide img')).every(img => img.complete && img.naturalWidth > 0));
      assert.equal(await page.locator('.app-slide .primary-link').count(), appNames.length);
      assert.equal(await page.locator('.app-slide .secondary-link').count(), appNames.length);
      for (const app of appNames) {
        assert.equal(await page.locator(`#app-${app} .demo-panel code`).textContent(), `make demo APP=${app}`);
      }
      const trigger = page.locator('#app-golang-starter .demo-trigger');
      const panel = page.locator('#demo-golang-starter');
      assert.equal(await panel.isVisible(), false);
      if (profile.options.hasTouch) await trigger.tap();
      else await trigger.hover();
      await panel.waitFor({ state: 'visible' });
      await trigger.focus();
      await page.mouse.move(0, 0);
      assert.ok(await panel.isVisible());
      await page.locator('#carousel').focus();
      await panel.waitFor({ state: 'hidden' });
      await page.locator('#next').click();
      await centered(page, ids[initial + 1]);
      await page.locator('#previous').click();
      await centered(page, ids[initial]);
      await page.locator('#carousel').focus();
      await page.keyboard.press('Home');
      await centered(page, ids[0]);
      await page.locator('#previous').click();
      await centered(page, ids.at(-1));
      await page.locator('#next').click();
      await centered(page, ids[0]);
      await page.locator('#carousel').focus();
      await page.keyboard.press('End');
      await centered(page, ids.at(-1));
      await page.keyboard.press('Home');
      await centered(page, ids[0]);

      // Check smooth motion as well as the reduced-motion navigation above.
      await page.emulateMedia({ reducedMotion: 'no-preference' });
      await page.locator('#next').click();
      await centered(page, ids[1]);
      await page.emulateMedia({ reducedMotion: 'reduce' });

      // Exercise scroll snapping independently of the carousel buttons.
      await page.locator('#carousel').evaluate((carousel, id) => {
        const slide = document.getElementById(id);
        carousel.scrollLeft = slide.offsetLeft - (carousel.clientWidth - slide.offsetWidth) / 2;
      }, ids[2]);
      await centered(page, ids[2]);
      const jump = page.locator('.app-jump[href="#app-golang-starter"]');
      if (profile.options.hasTouch) await jump.tap();
      else await jump.click();
      await centered(page, 'app-golang-starter');
      await page.reload();
      await centered(page, 'app-golang-starter');
      await page.locator('#app-golang-starter .primary-link').click();
      await page.waitForURL('**/docs/apps/golang-starter/');
      assert.equal(await page.locator('.package-content h1').textContent(), 'Package main');
      await noOverflow(page);
      await page.locator('.package-sidebar a[href$="/internal/starter/"]').click();
      await page.waitForURL('**/internal/starter/');
      assert.ok(await page.locator('.declaration').count() > 0);
      await noOverflow(page);
      await page.locator('.symbol-index a').first().click();
      assert.ok(new URL(page.url()).hash);
      await page.goto(origin + 'docs/');
      assert.equal(await page.locator('.doc-app-grid a').count(), appNames.length);
      assert.ok(await page.locator('.shared-packages a').count() > 0);
      await noOverflow(page);
      assert.deepEqual(failures, []);

      // Static links and docs remain usable when JavaScript is disabled.
      const fallback = await browser.newPage({ ...profile.options, javaScriptEnabled: false });
      await fallback.goto(origin);
      assert.equal(await fallback.locator('.app-slide .primary-link').count(), appNames.length);
      await fallback.locator('#app-golang-starter .primary-link').click();
      await fallback.waitForURL('**/docs/apps/golang-starter/');
    } finally {
      await browser.close();
    }
  });
}
