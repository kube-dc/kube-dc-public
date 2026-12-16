/** Run against a served production build. Development builds have no search index. */
const assert = require('node:assert/strict');
const {chromium} = require('playwright');

async function main() {
  const browser = await chromium.launch();
  try {
    const page = await browser.newPage({
      baseURL: process.argv[2] || 'http://localhost:3000',
      viewport: {width: 1440, height: 900},
      colorScheme: 'dark',
    });
    const errors = [];
    page.on('pageerror', (error) => errors.push(error.message));
    page.setDefaultTimeout(15000);

    async function visit(path) {
      const response = await page.goto(path, {waitUntil: 'domcontentloaded'});
      assert.equal(response.status(), 200, path);
      await page.waitForSelector('html[data-has-hydrated="true"]');
      await page.evaluate(() => document.fonts.ready);
      assert.equal(await page.locator('h1').count(), 1, path);
      assert.ok(
        await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
        path,
      );
    }

    await visit('/');
    await page.locator('.landing .search-everything-trigger').click();
    await page.locator('#docs-search input').fill('deploy');
    await page.locator('#docs-search [class*="suggestion"]').first().waitFor();
    await page.keyboard.press('Escape');
    await page.locator('dialog[open]').waitFor({state: 'hidden'});

    await visit('/cloud/');
    assert.equal(await page.locator('.topic-grid .tile').count(), 9);
    await page.locator('.tree-filter input').fill('capabilities');
    await page.locator('.navigation-tree a[href="/cloud/core-features"]').click();
    await page.getByRole('button', {name: 'Expand diagram'}).click();
    await page.getByRole('button', {name: 'Close diagram'}).click();
    await page.locator('.topbar .theme').click();
    await page.waitForSelector('html[data-theme="light"]');
    await page.locator('.outline a[href="#projects"]').click();
    await page.waitForURL(/#projects$/);
    await page.keyboard.press('Control+k');
    await page.locator('#docs-search input').waitFor();
    await page.keyboard.press('Escape');

    for (const [slug, id] of [
      ['what-is-kube-dc', 'first-application-explainer'],
      ['core-concepts', 'cloud-resource-model-explainer'],
      ['core-features', 'access-options-explainer'],
    ]) {
      await visit('/cloud/' + slug + '/');
      const model = page.locator('article figure[data-diagram-id]');
      assert.equal(await model.count(), 1);
      assert.equal(await model.getAttribute('data-diagram-id'), id);
      assert.equal(await model.locator(':scope > .plot .node').count(), 6);
    }

    await visit('/cloud/networking-overview/');
    const rail = page.locator('.rail');
    const tree = page.locator('.navigation-tree');
    for (const label of ['Security & Identity', 'Storage & Data']) {
      await rail.getByRole('button', {name: label, exact: true}).click();
      assert.equal(await rail.locator('[aria-pressed=true]').getAttribute('title'), label);
      assert.equal(await tree.locator('.browsing[open] > summary').innerText(), label);
      assert.equal(await tree.locator('[aria-current=page]').innerText(), 'How networking works');
    }
    await tree
      .locator('summary')
      .filter({hasText: /^Applications$/})
      .click();
    assert.equal(await rail.locator('.active').getAttribute('title'), 'Applications');
    const diagram = page.locator('[data-diagram-id="fip-to-vm-explainer"]');
    await diagram.getByRole('button', {name: 'Expand diagram'}).click();
    await diagram.locator('dialog[open] [data-diagram-scroll]').waitFor();
    await page.keyboard.press('Escape');
    await diagram.locator('dialog').waitFor({state: 'detached'});
    await tree.locator('a[href="/cloud/kms"]').click();
    await page.waitForURL(/\/cloud\/kms\/?$/);
    await rail.locator('[title="Security & Identity"][aria-pressed=true]').waitFor();
    assert.match(await tree.locator('a.selected').innerText(), /KMS/);
    const gap = await page.evaluate(
      () =>
        document.querySelector('.theme-layout-footer').getBoundingClientRect().top -
        document.querySelector('.pagination-nav').getBoundingClientRect().bottom,
    );
    assert.ok(gap >= 32, 'Pagination must clear the footer');

    await visit('/cloud/dashboard-overview/');
    await page.locator('.screen-preview').first().click();
    await page.getByRole('button', {name: 'Actual size'}).click();
    await page.locator('.screen-viewer img.actual-size').waitFor();
    await page.keyboard.press('Escape');
    await page.locator('.screen-viewer').waitFor({state: 'detached'});

    await visit('/cloud/deploy-first-app/#1-create-the-application');
    await page.locator('[id="1-create-the-application"]').waitFor();
    await page.locator('.snippet .code-tools button').first().waitFor();
    await page.getByRole('button', {name: 'Copy page options'}).click();
    await page.getByText('Copy page as Markdown for LLMs').waitFor();
    await page.keyboard.press('Escape');

    for (const width of [1440, 1024, 390]) {
      await page.setViewportSize({width, height: 850});
      for (const path of ['/platform/', '/datasheet/', '/cloud/core-features/']) {
        await visit(path);
        await page.locator('.prose > header > h1').waitFor();
      }
    }
    await page.getByRole('button', {name: 'Open navigation'}).click();
    await page.locator('#guide-nav a[aria-current="page"]').waitFor();
    await page.getByRole('button', {name: 'Close navigation'}).click();
    await visit('/cloud/networking-overview/');
    await page.locator('[data-diagram-id="fip-to-vm-explainer"] [data-diagram-stack]').waitFor();
    assert.deepEqual(errors, []);
    console.log(
      'Passed theme checks for navigation, search, diagrams, articles and mobile layout.',
    );
  } finally {
    await browser.close();
  }
}
main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
