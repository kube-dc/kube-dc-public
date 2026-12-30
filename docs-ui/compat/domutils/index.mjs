// Cheerio Select 2 and CSS Select 4/5 still import isTag from domutils.
// domutils 4 delegates this check to domhandler.
export * from 'domutils-v4';
export { isTag } from 'domhandler';
