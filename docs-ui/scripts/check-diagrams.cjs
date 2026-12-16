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
    // Boundary strokes need a visible gutter on both sides. A card or label can be
    // inside or outside a group, and groups can nest in either direction.
    const inset = (a, b) =>
      Math.min(a.x - b.x, a.y - b.y, b.x + b.width - a.x - a.width, b.y + b.height - a.y - a.height);
    const gap = (a, b) =>
      Math.max(a.x - b.x - b.width, b.x - a.x - a.width, a.y - b.y - b.height, b.y - a.y - a.height);
    const clearance = (item, frame) => Math.max(gap(item, frame), inset(item, frame));
    const groups = [...svg.querySelectorAll('[data-diagram-boundary]')].map((group) => ({
      frame: group.querySelector(':scope > rect').getBBox(),
      title: group.querySelector('text').textContent,
      heading: group.querySelector('rect:nth-of-type(2)').getBBox(),
    }));
    const nodes = [...svg.querySelectorAll('[data-diagram-node] > rect, [data-diagram-callout] > rect')];
    const decorations = svg.querySelectorAll(
      '[data-diagram-edge] rect, [data-diagram-edge] text, [data-diagram-section-label] line, ' +
        '[data-diagram-boundary] > rect:nth-of-type(2), [data-diagram-boundary-label]',
    );
    for (const [i, {frame, title, heading}] of groups.entries()) {
      for (const other of groups.slice(0, i)) {
        if (Math.max(gap(frame, other.frame), inset(frame, other.frame), inset(other.frame, frame)) < 10)
          fail(title + ' too close to ' + other.title);
      }
      for (const node of nodes) {
        const box = node.getBBox();
        if (clearance(box, frame) < 10 || gap(box, heading) < 4)
          fail(node.parentElement.querySelector('text').textContent + ' too close to ' + title);
      }
      for (const el of decorations) {
        if (clearance(el.getBBox(), frame) < 8)
          fail(el.parentElement.querySelector('text').textContent + ' too close to ' + title);
      }
    }
    for (const line of svg.querySelectorAll('[data-diagram-section-label] line')) {
      if (nodes.some((node) => gap(line.getBBox(), node.getBBox()) < 8))
        fail('card too close to divider for ' + line.parentElement.querySelector('text').textContent);
    }

    const obstacles = [
      ...svg.querySelectorAll(
        '[data-diagram-edge] text, [data-diagram-boundary] > rect:nth-of-type(2), [data-diagram-boundary-label], ' +
          '[data-diagram-section-label] text, [data-diagram-node] > rect, [data-diagram-callout] > rect',
      ),
    ].map((el) => ({
      box: el.getBBox(),
      title: el.textContent || el.parentElement.querySelector('text').textContent,
    }));
    const sampleStep = 2;
    for (const edge of svg.querySelectorAll('[data-diagram-edge-path]')) {
      const length = edge.getTotalLength();
      const runs = groups.map(() => 0);
      for (let distance = 1; distance < length; distance += sampleStep) {
        const {x, y} = edge.getPointAtLength(distance);
        // A connector may cross a border, but must not run along it.
        for (const [i, {frame, title}] of groups.entries()) {
          const offset = inset({x, y, width: 0, height: 0}, frame);
          runs[i] = Math.abs(offset) < 5 ? runs[i] + sampleStep : 0;
          if (runs[i] === 16) fail('line follows border of ' + title);
        }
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
