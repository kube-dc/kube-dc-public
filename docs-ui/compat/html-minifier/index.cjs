// Docusaurus and html-webpack-plugin require a CommonJS minify() function.
// HTML Minifier publishes only an ES module and combines the two type options.
exports.minify = async (html, options = {}) => {
  const {minify} = await import('html-minifier');
  const {sortClassName, removeScriptTypeAttributes, removeStyleLinkTypeAttributes, ...settings} = options;
  if (sortClassName !== undefined) settings.sortClassNames = sortClassName;
  if (removeScriptTypeAttributes && removeStyleLinkTypeAttributes) {
    settings.removeDefaultTypeAttributes = true;
  }
  return minify(html, settings);
};
