import {copyFile, readdir} from 'node:fs/promises';
import {basename, dirname, join} from 'node:path';
import previousAssets from './previous-assets.json';

const sourceName = (file: string) => file.replace(/-[a-f0-9]{32}(?=\.)/, '');

// Docusaurus gives updated screenshots and downloads new content hashes.
// Keep published URLs usable in bookmarks, support tickets and external guides.
export default function previousAssetLinks() {
  return {
    name: 'previous-asset-links',
    async postBuild({outDir}: {outDir: string}) {
      // Only resolve against the files emitted by this build. Two previous
      // versions of a download can both point to the same current file.
      const emitted = new Map<string, string[]>();
      for (const asset of previousAssets) {
        const directory = join(outDir, dirname(asset));
        const files = emitted.get(directory) ?? (await readdir(directory));
        emitted.set(directory, files);
        if (files.includes(basename(asset))) continue;
        const matches = files.filter((file) => sourceName(file) === sourceName(basename(asset)));
        if (matches.length !== 1)
          throw new Error('Cannot resolve previous documentation asset ' + asset);
        await copyFile(join(directory, matches[0]!), join(outDir, asset));
      }
    },
  };
}
