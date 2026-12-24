// Copies the self-hosted font files and their licence texts from the pinned
// @fontsource-variable packages into src/fonts. Run after bumping either package:
//
//   pnpm fonts:sync
//
// The copies are committed so builds never touch a font CDN or node_modules layout.
import { copyFile, mkdir, readFile, writeFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import path from 'node:path';

const require = createRequire(import.meta.url);
const outDir = path.join(import.meta.dirname, '..', 'src', 'fonts');

const families = [
  {
    pkg: '@fontsource-variable/inter',
    licence: 'inter-OFL.txt',
    // Weight axis only: the interface never needs Inter's display optical sizes.
    files: ['inter-latin-wght-normal.woff2', 'inter-latin-ext-wght-normal.woff2'],
  },
  {
    pkg: '@fontsource-variable/source-serif-4',
    licence: 'source-serif-4-OFL.txt',
    // Optical-size and weight axes: titles from 20px to 56px use the matching cut.
    files: ['source-serif-4-latin-opsz-normal.woff2', 'source-serif-4-latin-ext-opsz-normal.woff2'],
  },
];

await mkdir(outDir, { recursive: true });

const versions = [];
for (const family of families) {
  const pkgDir = path.dirname(require.resolve(`${family.pkg}/package.json`));
  const { version } = JSON.parse(await readFile(path.join(pkgDir, 'package.json'), 'utf8'));
  for (const file of family.files) {
    await copyFile(path.join(pkgDir, 'files', file), path.join(outDir, file));
  }
  await copyFile(path.join(pkgDir, 'LICENSE'), path.join(outDir, family.licence));
  versions.push(`${family.pkg}@${version}: ${family.files.join(', ')} (${family.licence})`);
}

const readme = `Self-hosted fonts, copied by scripts/sync-fonts.mjs. Do not edit by hand.

Both families are licensed under the SIL Open Font License 1.1; the licence texts
sit next to the files they cover.

${versions.map((line) => `- ${line}`).join('\n')}
`;
await writeFile(path.join(outDir, 'README.txt'), readme);

console.log(`Synced ${versions.length} font families into ${path.relative(process.cwd(), outDir)}`);
