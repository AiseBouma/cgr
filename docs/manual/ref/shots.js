const { chromium } = require('playwright');
const designs = require('/tmp/ref/designs.json');
(async () => {
  const b = await chromium.launch();
  for (const kind of Object.keys(designs)) {
    const d = designs[kind];
    const p = await b.newPage({ viewport: { width: d.gui.width, height: d.gui.height }, deviceScaleFactor: 2 });
    p.on('pageerror', (e) => console.log(kind, 'error', e.message));
    await p.goto('http://localhost:8766/index.html?k=' + kind);
    await p.waitForFunction(() => window.ready);
    if (kind === 'Dialog' || kind === 'Drawer') await p.evaluate((k) => fire('gui:set', [k + '1', 'open', true]), kind);
    await p.waitForTimeout(kind === 'Loading' || kind === 'Skeleton' ? 350 : 150);
    if (kind === 'Autocomplete') {
      await p.click('.wf-auto input');
      await p.keyboard.type('a');
      await p.waitForTimeout(150);
      await p.screenshot({ path: `/tmp/manual/items/${kind}.png` });
    } else if (kind === 'Drawer') {
      await p.waitForTimeout(250);
      await p.evaluate(() => document.activeElement && document.activeElement.blur());
      await p.screenshot({ path: `/tmp/manual/items/${kind}.png` });
    } else if (kind === 'DateRange') {
      await p.click('.wf-daterange-field');
      await p.waitForTimeout(150);
      await p.screenshot({ path: `/tmp/manual/items/${kind}.png` });
    } else if (kind === 'Dialog') {
      await p.evaluate(() => document.activeElement && document.activeElement.blur());
      await p.screenshot({ path: `/tmp/manual/items/${kind}.png` });
    } else {
      // the items of the design together, with a small margin
      const box = await p.evaluate(() => {
        const r = [...document.querySelectorAll('.wf-gui > [data-name]')].map((e) => e.getBoundingClientRect());
        const x = Math.min(...r.map((q) => q.left)), y = Math.min(...r.map((q) => q.top));
        return { x: x - 10, y: y - 10, width: Math.max(...r.map((q) => q.right)) - x + 20, height: Math.max(...r.map((q) => q.bottom)) - y + 20 };
      });
      box.x = Math.max(0, box.x); box.y = Math.max(0, box.y);
      await p.screenshot({ path: `/tmp/manual/items/${kind}.png`, clip: box });
    }
    await p.close();
  }
  await b.close();
})();
