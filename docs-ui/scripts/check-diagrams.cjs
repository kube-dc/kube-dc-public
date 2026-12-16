/** After build, serve the site and run node scripts/check-diagrams.cjs http://localhost:3000 */
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {chromium} = require('playwright');

// Discover the actual placements so new diagrams and reused components get the same coverage.
function pages() {
  const root = path.join(__dirname, '../build');
  const results = [];
  for (const file of fs.readdirSync(root, {recursive: true})) {
    if (path.basename(file) !== 'index.html') continue;
    const html = fs.readFileSync(path.join(root, file), 'utf8');
    const ids = [...html.matchAll(/<figure\b[^>]*\bdata-diagram-id="([^"]+)"/g)].map((m) => m[1]);
    if (ids.length) results.push({route: '/' + file.split(path.sep).join('/').slice(0, -10), ids});
  }
  assert.ok(results.length, 'No diagram pages found in the build');
  return results;
}

function checkLayout(figures) {
  const problems = [];
  const intersects = (a, b) =>
    a.x < b.right - 1 && a.right > b.x + 1 && a.y < b.bottom - 1 && a.bottom > b.y + 1;
  for (const figure of figures) {
    const id = figure.dataset.diagramId;
    const fail = (what) => problems.push(id + ' / ' + what);
    const cards = figure.querySelector(':scope > .plot, [data-diagram-stack]');
    if (cards?.clientWidth) {
      if (cards.scrollWidth > cards.clientWidth + 1) fail('overflow in responsive layout');
      for (const node of cards.querySelectorAll('.node, [data-tone]')) {
        if (node.scrollWidth > node.clientWidth + 1) fail('overflow in ' + node.innerText);
      }
      continue;
    }
    const svg = figure.querySelector('[data-diagram-scroll] > svg');
    if (!svg?.clientWidth) {
      fail('diagram missing');
      continue;
    }
    // Use individual text lines, since SVG text can contain several tspans.
    const labels = [...svg.querySelectorAll('text:not(:has(tspan)),tspan')];
    const boxes = labels.map((label) => label.getBoundingClientRect());
    for (const [i, label] of labels.entries()) {
      const box = boxes[i];
      for (let j = 0; j < i; j++) {
        if (intersects(box, boxes[j])) fail(label.textContent + ' overlaps ' + labels[j].textContent);
      }
      const node = label.closest('[data-diagram-node],[data-diagram-callout]');
      if (!node) continue;
      const rect = node.querySelector(':scope > rect').getBoundingClientRect();
      if (
        box.left < rect.left ||
        box.right > rect.right ||
        box.top < rect.top ||
        box.bottom > rect.bottom
      )
        fail('clipped text in ' + label.textContent);
      const icon = node.querySelector('svg');
      if (icon && intersects(icon.getBoundingClientRect(), box))
        fail('icon overlaps ' + label.textContent);
    }

    // Work in SVG coordinates for paths, including the parts outside a mobile viewport.
    const obstacles = [
      ...svg.querySelectorAll(
        '[data-diagram-edge] text, [data-diagram-boundary-label], [data-diagram-section-label] text, [data-diagram-node] > rect, [data-diagram-callout] > rect',
      ),
    ].map((el) => ({
      box: el.getBBox(),
      title: el.textContent || el.parentElement.querySelector('text').textContent,
    }));
    for (const edge of svg.querySelectorAll('[data-diagram-edge-path]')) {
      const length = edge.getTotalLength();
      for (let distance = 1; distance < length; distance += 2) {
        const {x, y} = edge.getPointAtLength(distance);
        const hit = obstacles.find(
          ({box: b}) => x > b.x + 1 && x < b.x + b.width - 1 && y > b.y + 1 && y < b.y + b.height - 1,
        );
        if (hit) {
          fail('line through ' + hit.title);
          break;
        }
      }
    }
  }
  return problems;
}

async function main() {
  const inventory = pages();
  const browser = await chromium.launch();
  let checks = 0;
  const failures = [];
  try {
    const page = await browser.newPage({
      baseURL: process.argv[2] || 'http://localhost:3000',
      reducedMotion: 'reduce',
    });
    for (const {route, ids} of inventory) {
      const response = await page.goto(route, {waitUntil: 'domcontentloaded'});
      assert.equal(response.status(), 200, route);
      await page.waitForSelector('html[data-has-hydrated=true]');
      const figures = page.locator('article figure[data-diagram-id]');
      assert.deepEqual(
        await figures.evaluateAll((nodes) => nodes.map((n) => n.dataset.diagramId)),
        ids,
        route,
      );
      await page.evaluate(() =>
        document.querySelectorAll('article details').forEach((el) => {
          el.open = true;
        }),
      );
      for (const width of [1440, 390]) {
        await page.setViewportSize({width, height: 900});
        for (const mode of ['light', 'dark']) {
          await page.evaluate(async (theme) => {
            document.documentElement.dataset.theme = theme;
            await new Promise(requestAnimationFrame);
            await document.fonts.ready;
          }, mode);
          const issues = await figures.evaluateAll(checkLayout);
          for (const issue of issues) failures.push([route, width, mode, issue].join(' '));
          checks += ids.length;
        }
      }
    }
    console.log(checks + ' diagram checks across ' + inventory.length + ' pages');
    assert.equal(failures.length, 0, failures.join('\n'));
  } finally {
    await browser.close();
  }
}
main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
