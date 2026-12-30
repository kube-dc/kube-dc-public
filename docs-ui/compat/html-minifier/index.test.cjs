const assert = require('node:assert/strict');
const {createRequire} = require('node:module');
const {test} = require('node:test');

for (const consumer of ['@docusaurus/bundler', 'html-webpack-plugin']) {
  test(consumer + ' uses the shared minifier and preserves React markers', async () => {
    const load = createRequire(require.resolve(consumer));
    const {minify} = load('html-minifier-terser');
    assert.equal(minify, require('./index.cjs').minify);
    const html = '<!--$--><span class="z a">Hi</span><!--/$--><script type="text/javascript">run()</script>';
    const result = await minify(html, {
      sortClassName: false,
      removeComments: false,
      removeScriptTypeAttributes: true,
      removeStyleLinkTypeAttributes: true,
    });
    assert.equal(result, html.replace(' type="text/javascript"', ''));
  });
}
