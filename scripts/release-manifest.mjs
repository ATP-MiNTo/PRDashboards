// What a desktop release needs besides the bundles: the files to upload, with the names GitHub
// keeps (spaces replaced), and the updater manifest `latest.json`. Node only, no dependencies.
// Used by `.github/workflows/release.yml`:
//
//   node scripts/release-manifest.mjs stage --bundle <bundle dir> --out <dir>
//   node scripts/release-manifest.mjs manifest --tag vX.Y.Z --assets <dir> --out latest.json
//
// `stage` copies the installers, the updater archives and the signatures of one build. `manifest`
// reads the signatures of the whole release (downloaded from the draft; the installers need not be there) and writes `latest.json` with
// the platforms windows-x86_64 (NSIS setup), darwin-aarch64 (.app.tar.gz) and linux-x86_64
// (AppImage), each with its signature. The functions are exported so tests can run them alone.
import { copyFileSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync } from 'node:fs';
import { basename, join } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const root = fileURLToPath(new URL('..', import.meta.url));
export const REPO = 'ATP-MiNTo/PRDashboards';
/** How many CHANGELOG entries `notes` carries. */
export const NOTES_ENTRIES = 30;
const SEMVER = /^\d+\.\d+\.\d+$/;
const ENTRY = /^## \[(\d+\.\d+\.\d+)\] - \d{4}-\d{2}-\d{2}$/;

/** The CHANGELOG entries as `{ version, text }`, newest first, each as its raw markdown. */
export function changelogEntries(changelog) {
  const entries = [];
  let current = null;
  for (const line of changelog.split(/\r?\n/)) {
    if (line.startsWith('## ')) {
      current = null;
      const m = ENTRY.exec(line);
      if (m) {
        current = { version: m[1], lines: [line] };
        entries.push(current);
      }
    } else if (current) {
      current.lines.push(line);
    }
  }
  return entries.map((e) => ({ version: e.version, text: e.lines.join('\n').trimEnd() }));
}

/** The newest `count` entries joined, as the manifest `notes`. */
export function notesFor(changelog, count = NOTES_ENTRIES) {
  return `${changelogEntries(changelog)
    .slice(0, count)
    .map((e) => e.text)
    .join('\n\n')}\n`;
}

/** The version of a `vX.Y.Z` tag. Throws unless it is that and equals `VERSION`. */
export function versionOfTag(tag, version) {
  const m = /^v(\d+\.\d+\.\d+)$/.exec(tag);
  if (!m || !SEMVER.test(version)) throw new Error(`The tag "${tag}" is not vX.Y.Z.`);
  if (m[1] !== version) throw new Error(`The tag ${tag} does not equal VERSION ${version}.`);
  return version;
}

/** The name an asset is uploaded under. GitHub turns spaces into dots, so spaces become dashes. */
export function assetName(name) {
  return name.replaceAll(/\s+/g, '-');
}

/** The download address of an uploaded asset. */
export function assetUrl(tag, name) {
  return `https://github.com/${REPO}/releases/download/${encodeURIComponent(tag)}/${encodeURIComponent(assetName(name))}`;
}

/** Every file below `dir`, as full paths. */
export function walk(dir) {
  const out = [];
  for (const name of readdirSync(dir)) {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) out.push(...walk(path));
    else out.push(path);
  }
  return out;
}

/** The one file whose name matches `pattern`. Throws when there is none or more than one. */
export function only(files, pattern, what) {
  const found = files.filter((f) => pattern.test(basename(f)));
  if (found.length !== 1) throw new Error(`Expected one ${what}, found ${String(found.length)}.`);
  return found[0];
}

/** The manifest the updater reads. `platforms` maps a target to `{ signature, url }`. */
export function buildManifest({ version, notes, pubDate, platforms }) {
  return { version, notes, pub_date: pubDate, platforms };
}

/** The platforms of the manifest and the file of each that carries the update. */
export const PLATFORMS = [
  ['windows-x86_64', /-setup\.exe$/, 'Windows -setup.exe'],
  ['darwin-aarch64', /\.app\.tar\.gz$/, 'macOS .app.tar.gz'],
  ['linux-x86_64', /\.AppImage$/, 'Linux .AppImage'],
];

/** The signature of the file that carries an update, found by the signature's own name. */
function platform(tag, files, pattern, what) {
  const sigs = files.filter(
    (f) => basename(f).endsWith('.sig') && pattern.test(basename(f).slice(0, -'.sig'.length)),
  );
  if (sigs.length !== 1) throw new Error(`Expected one ${what} signature, found ${String(sigs.length)}.`);
  const signature = readFileSync(sigs[0], 'utf8').trim();
  if (!signature) throw new Error(`${basename(sigs[0])} is empty.`);
  return { signature, url: assetUrl(tag, basename(sigs[0]).slice(0, -'.sig'.length)) };
}

/** Files that go to the release as they are: installers, updater archives and signatures. */
export const UPLOAD = /\.(dmg|msi|exe|deb|AppImage|sig)$|\.app\.tar\.gz$/;

/** Copies the uploadable files of one build into `out`, renamed. Returns the new names. */
export function stage({ bundle, out }) {
  const files = walk(bundle).filter((f) => UPLOAD.test(basename(f)));
  if (files.length === 0) throw new Error(`No installer or signature found in ${bundle}.`);
  mkdirSync(out, { recursive: true });
  const names = new Set();
  for (const file of files) {
    const name = assetName(basename(file));
    if (names.has(name)) throw new Error(`Two files would be uploaded as ${name}.`);
    names.add(name);
    copyFileSync(file, join(out, name));
  }
  return [...names].sort();
}

/** Writes latest.json from the assets of the whole release. Everything is read before the write. */
export function manifest({ tag, assets, out, now = new Date() }) {
  const version = versionOfTag(tag, readFileSync(join(root, 'VERSION'), 'utf8').trim());
  const changelog = readFileSync(join(root, 'CHANGELOG.md'), 'utf8');
  if (!changelogEntries(changelog).some((e) => e.version === version)) {
    throw new Error(`CHANGELOG.md has no entry for ${version}.`);
  }
  const files = walk(assets);
  const platforms = Object.fromEntries(
    PLATFORMS.map(([key, pattern, what]) => [key, platform(tag, files, pattern, what)]),
  );
  const body = buildManifest({
    version,
    notes: notesFor(changelog),
    pubDate: now.toISOString(),
    platforms,
  });
  writeFileSync(out, `${JSON.stringify(body, null, 2)}\n`);
  return body;
}

function arg(name) {
  const i = process.argv.indexOf(`--${name}`);
  const value = i === -1 ? undefined : process.argv[i + 1];
  if (!value) throw new Error(`--${name} is required.`);
  return value;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  try {
    const command = process.argv[2];
    if (command === 'stage') {
      const names = stage({ bundle: arg('bundle'), out: arg('out') });
      console.log(`release-manifest: staged ${String(names.length)} files.`);
    } else if (command === 'manifest') {
      const body = manifest({ tag: arg('tag'), assets: arg('assets'), out: arg('out') });
      console.log(`release-manifest: latest.json for ${body.version}.`);
    } else {
      throw new Error('Usage: release-manifest.mjs stage|manifest ...');
    }
  } catch (error) {
    console.error(`release-manifest failed: ${error instanceof Error ? error.message : 'error'}`);
    process.exit(1);
  }
}
