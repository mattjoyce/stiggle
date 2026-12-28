// Copies the part of Web Awesome that the page uses to static/lib, with the
// icons and licences, and writes the list of files with checksums to
// vendored.txt. Run it again for each upgrade or new component:
//
//   npm pack --ignore-scripts @awesome.me/webawesome@3.16.0 @fortawesome/fontawesome-free@7.3.0
//   (unpack each one in its own empty directory outside this repo)
//   node internal/page/vendor.js <webawesome package directory> <fontawesome package directory>
//
// It reads the packages and runs nothing from them.
import { createHash } from 'node:crypto';
import { cpSync, existsSync, mkdirSync, readFileSync, readdirSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import path from 'node:path';

const WEB_AWESOME = '3.16.0';
const FONT_AWESOME = '7.3.0';

const entries = [
  ...['button', 'dialog', 'icon', 'progress-bar', 'split-panel'].map((name) => `components/${name}/${name}.js`),
  'components/icon/library.js',
  'styles/themes/default.css',
];
const icons = ['check', 'circle-xmark', 'clock', 'eraser', 'hand', 'pause', 'play', 'table-columns', 'trash', 'triangle-exclamation', 'xmark'];

// The packages inside the library files. Each one has its licence in
// static/third-party-notices.txt.
const noticed = ['@lit/reactive-element', '@shoelace-style/localize', 'lit-element', 'lit-html', 'nanoid'];

const [webAwesome, fontAwesome] = process.argv.slice(2);
if (!fontAwesome) fail('Give the two package directories. Refer to the start of this file.');
checkVersion(webAwesome, WEB_AWESOME);
checkVersion(fontAwesome, FONT_AWESOME);

// dist-cdn has only relative imports. dist needs a bundler.
const library = path.join(webAwesome, 'dist-cdn');
const files = new Map();
const bundled = new Set();
const waiting = [...entries];
while (waiting.length > 0) {
  const file = waiting.pop();
  if (files.has(file)) continue;
  const text = readFileSync(path.join(library, file), 'utf8');
  files.set(file, path.join(library, file));
  for (const [, name] of text.matchAll(/node_modules\/((?:@[^/\s]+\/)?[^/\s]+)\//g)) bundled.add(name);
  for (const target of imports(file, text)) {
    const relative = file.endsWith('.css') ? !target.includes(':') : target.startsWith('.');
    if (!relative) fail(`${file} imports ${target}, which is not a file of the library.`);
    waiting.push(path.posix.join(path.posix.dirname(file), target));
  }
}
const unknown = [...bundled].filter((name) => !noticed.includes(name));
if (unknown.length > 0) fail(`Add the licence of ${unknown.join(', ')} to third-party-notices.txt and the name to this script.`);

const page = import.meta.dirname;
// Not "vendor": Go leaves directories with that name out of a module download.
const target = path.join(page, 'static', 'lib');
// A copy that fails must not damage the library that is there.
const staging = path.join(page, 'lib-new');
rmSync(staging, { recursive: true, force: true });
process.on('exit', () => rmSync(staging, { recursive: true, force: true }));
for (const [file, from] of files) copy(from, path.join('webawesome', file));
copy(path.join(webAwesome, 'LICENSE.md'), 'webawesome/LICENSE.md');
for (const icon of icons) copy(path.join(fontAwesome, 'svgs', 'solid', `${icon}.svg`), `icons/${icon}.svg`);
copy(path.join(fontAwesome, 'LICENSE.txt'), 'icons/LICENSE.txt');

const copied = readdirSync(staging, { recursive: true, withFileTypes: true })
  .filter((entry) => entry.isFile())
  .map((entry) => path.join(entry.parentPath, entry.name));
let bytes = 0;
const list = copied.map((file) => {
  const content = readFileSync(file);
  bytes += content.length;
  const name = path.relative(staging, file).split(path.sep).join('/');
  return { name, line: `${createHash('sha256').update(content).digest('hex')}  ${name}\n` };
});
list.sort((a, b) => (a.name < b.name ? -1 : 1));
rmSync(target, { recursive: true, force: true });
renameSync(staging, target);
writeFileSync(path.join(page, 'vendored.txt'), list.map((file) => file.line).join(''));
console.log(`${copied.length} files, ${bytes} bytes`);

function imports(file, text) {
  if (file.endsWith('.css')) {
    const code = text.replace(/\/\*[^]*?\*\//g, '');
    return [...code.matchAll(/@import\s+(?:url\()?\s*["']([^"')]+)/g)].map((match) => match[1]);
  }
  const code = text.replace(/^[ \t]*\/\*[^]*?\*\//gm, '').replace(/^[ \t]*\/\/.*$/gm, '');
  if (/\bimport\(/.test(code)) fail(`${file} loads a file at run time. Find out which one and add it to the entries.`);
  return [
    ...code.matchAll(/^[ \t]*(?:import|export)\b[^;'"`()]*?\bfrom\s*["']([^"']+)["']/gm),
    ...code.matchAll(/^[ \t]*import\s*["']([^"']+)["']/gm),
  ].map((match) => match[1]);
}

function copy(from, to) {
  mkdirSync(path.dirname(path.join(staging, to)), { recursive: true });
  cpSync(from, path.join(staging, to));
}

function checkVersion(directory, want) {
  const file = path.join(directory, 'package.json');
  if (!existsSync(file)) fail(`${directory} is not a package directory: it has no package.json.`);
  const { version } = JSON.parse(readFileSync(file, 'utf8'));
  if (version !== want) fail(`${directory} has version ${version}, not ${want}. Correct the version in this script if you upgrade.`);
}

function fail(message) {
  console.error(message);
  process.exit(1);
}
