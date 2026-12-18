import assert from 'node:assert/strict';
import { mkdirSync, mkdtempSync, readFileSync, readdirSync, unlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import {
  assetName,
  assetUrl,
  buildManifest,
  changelogEntries,
  manifest,
  notesFor,
  only,
  stage,
  versionOfTag,
} from './release-manifest.mjs';

const CHANGELOG = `# Changelog

Intro.

## [2.12.0] - 2026-12-17

### Added

- Desktop app.

## [2.11.0] - 2026-12-10

### Fixed

- A thing.

## [2.10.0] - 2026-12-01

- Old.
`;

const tmp = () => mkdtempSync(join(tmpdir(), 'relman-'));
const touch = (dir, name, text = 'x') => {
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, name), text);
};
const version = readFileSync(new URL('../VERSION', import.meta.url), 'utf8').trim();

test('entries and notes keep the raw markdown, newest first', () => {
  const entries = changelogEntries(CHANGELOG);
  assert.deepEqual(entries.map((e) => e.version), ['2.12.0', '2.11.0', '2.10.0']);
  assert.match(entries[0].text, /^## \[2\.12\.0\] - 2026-12-17\n\n### Added\n\n- Desktop app\.$/);
  assert.equal(notesFor(CHANGELOG, 2), `${entries[0].text}\n\n${entries[1].text}\n`);
  assert.equal(changelogEntries(CHANGELOG.replace(/\n/g, '\r\n')).length, 3);
});

test('notes carry at most 30 entries', () => {
  const many = Array.from({ length: 40 }, (_, i) => `## [1.${String(40 - i)}.0] - 2026-01-01\n\n- x`).join('\n\n');
  assert.equal(changelogEntries(notesFor(many)).length, 30);
});

test('the tag must be vX.Y.Z and equal VERSION', () => {
  assert.equal(versionOfTag('v1.2.3', '1.2.3'), '1.2.3');
  for (const tag of ['1.2.3', 'v1.2', 'v1.2.3-rc.1', 'vx', '']) {
    assert.throws(() => versionOfTag(tag, '1.2.3'), /not vX\.Y\.Z/, tag);
  }
  assert.throws(() => versionOfTag('v1.2.4', '1.2.3'), /does not equal/);
});

test('asset names and addresses', () => {
  assert.equal(assetName('PR Dashboards_2.12.0_x64-setup.exe'), 'PR-Dashboards_2.12.0_x64-setup.exe');
  assert.equal(
    assetUrl('v2.12.0', 'PR Dashboards.app.tar.gz'),
    'https://github.com/ATP-MiNTo/PRDashboards/releases/download/v2.12.0/PR-Dashboards.app.tar.gz',
  );
});

test('only() wants exactly one match', () => {
  assert.equal(only(['/a/x.exe', '/a/y.sig'], /\.exe$/, 'exe'), '/a/x.exe');
  assert.throws(() => only(['/a/y.sig'], /\.exe$/, 'exe'), /found 0/);
  assert.throws(() => only(['/a/1.exe', '/b/2.exe'], /\.exe$/, 'exe'), /found 2/);
});

test('stage copies installers and signatures with safe names', () => {
  const bundle = tmp();
  touch(join(bundle, 'nsis'), 'PR Dashboards_2.12.0_x64-setup.exe');
  touch(join(bundle, 'nsis'), 'PR Dashboards_2.12.0_x64-setup.exe.sig', 'sig');
  touch(join(bundle, 'msi'), 'PR Dashboards_2.12.0_x64_en-US.msi');
  touch(join(bundle, 'macos'), 'PR Dashboards.app.tar.gz');
  touch(join(bundle, 'macos', 'PR Dashboards.app', 'Contents'), 'Info.plist');
  touch(join(bundle, 'share'), 'notes.txt');
  const out = join(tmp(), 'staged');
  const names = stage({ bundle, out });
  assert.deepEqual(names, [
    'PR-Dashboards.app.tar.gz',
    'PR-Dashboards_2.12.0_x64-setup.exe',
    'PR-Dashboards_2.12.0_x64-setup.exe.sig',
    'PR-Dashboards_2.12.0_x64_en-US.msi',
  ]);
  assert.deepEqual(readdirSync(out).sort(), names);
  assert.throws(() => stage({ bundle: tmp(), out }), /No installer/);
});

test('stage refuses two files with one name', () => {
  const bundle = tmp();
  touch(join(bundle, 'a'), 'A B.exe');
  touch(join(bundle, 'b'), 'A-B.exe');
  assert.throws(() => stage({ bundle, out: join(tmp(), 'o') }), /Two files/);
});

function release() {
  const dir = tmp();
  touch(dir, `PR-Dashboards_${version}_x64-setup.exe`);
  touch(dir, `PR-Dashboards_${version}_x64-setup.exe.sig`, 'WINSIG\n');
  touch(dir, 'PR-Dashboards.app.tar.gz');
  touch(dir, 'PR-Dashboards.app.tar.gz.sig', 'MACSIG\n');
  touch(dir, `PR-Dashboards_${version}_amd64.AppImage`);
  touch(dir, `PR-Dashboards_${version}_amd64.AppImage.sig`, 'LINSIG\n');
  touch(dir, `pr-dashboards_${version}_amd64.deb`);
  return dir;
}

test('manifest needs only the signatures, not the installers', () => {
  const dir = tmp();
  touch(dir, `PR-Dashboards_${version}_x64-setup.exe.sig`, 'W');
  touch(dir, 'PR-Dashboards.app.tar.gz.sig', 'M');
  touch(dir, `PR-Dashboards_${version}_amd64.AppImage.sig`, 'L');
  const out = join(tmp(), 'latest.json');
  const m = manifest({ tag: `v${version}`, assets: dir, out });
  assert.equal(m.platforms['darwin-aarch64'].signature, 'M');
  assert.match(m.platforms['windows-x86_64'].url, /x64-setup\.exe$/);
});

test('manifest lists the three platforms with signatures and addresses', () => {
  const assets = release();
  const out = join(tmp(), 'latest.json');
  const now = new Date('2026-12-17T10:00:00Z');
  manifest({ tag: `v${version}`, assets, out, now });
  const m = JSON.parse(readFileSync(out, 'utf8'));
  assert.equal(m.version, version);
  assert.equal(m.pub_date, '2026-12-17T10:00:00.000Z');
  assert.match(m.notes, /^## \[\d+\.\d+\.\d+\] - \d{4}-\d{2}-\d{2}/);
  assert.deepEqual(Object.keys(m.platforms).sort(), ['darwin-aarch64', 'linux-x86_64', 'windows-x86_64']);
  assert.equal(m.platforms['windows-x86_64'].signature, 'WINSIG');
  assert.equal(m.platforms['darwin-aarch64'].signature, 'MACSIG');
  assert.equal(m.platforms['linux-x86_64'].signature, 'LINSIG');
  assert.equal(
    m.platforms['windows-x86_64'].url,
    `https://github.com/ATP-MiNTo/PRDashboards/releases/download/v${version}/PR-Dashboards_${version}_x64-setup.exe`,
  );
  assert.match(m.platforms['linux-x86_64'].url, /\.AppImage$/);
});

test('manifest fails before writing when something is missing', () => {
  const out = join(tmp(), 'latest.json');
  assert.throws(() => manifest({ tag: 'v0.0.1', assets: release(), out }), /does not equal/);
  const noSig = release();
  writeFileSync(join(noSig, 'PR-Dashboards.app.tar.gz.sig'), '');
  assert.throws(() => manifest({ tag: `v${version}`, assets: noSig, out }), /empty/);
  const missing = tmp();
  touch(missing, 'PR-Dashboards.app.tar.gz');
  assert.throws(() => manifest({ tag: `v${version}`, assets: missing, out }), /Expected one Windows -setup\.exe signature, found 0/);
  const twice = release();
  writeFileSync(join(twice, 'extra-setup.exe.sig'), 'x');
  assert.throws(() => manifest({ tag: `v${version}`, assets: twice, out }), /found 2/);
  const unsigned = release();
  unlinkSync(join(unsigned, `PR-Dashboards_${version}_amd64.AppImage.sig`));
  assert.throws(() => manifest({ tag: `v${version}`, assets: unsigned, out }), /Linux .AppImage signature, found 0/);
  assert.throws(() => readFileSync(out), /ENOENT/);
});

test('buildManifest has the fields the updater reads', () => {
  assert.deepEqual(buildManifest({ version: '1.0.0', notes: 'n', pubDate: 'd', platforms: {} }), {
    version: '1.0.0',
    notes: 'n',
    pub_date: 'd',
    platforms: {},
  });
});
