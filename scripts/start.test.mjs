import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));

function run(version) {
  const root = mkdtempSync(join(tmpdir(), 'start-'));
  try {
    mkdirSync(join(root, 'scripts'));
    copyFileSync(join(here, 'start.sh'), join(root, 'scripts', 'start.sh'));
    writeFileSync(join(root, 'VERSION'), version);
    return spawnSync('bash', [join(root, 'scripts', 'start.sh')], {
      encoding: 'utf8',
      env: { PATH: '/usr/bin:/bin' },
      timeout: 5000,
    });
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}

test('start.sh refuses a VERSION that is not MAJOR.MINOR.PATCH', () => {
  for (const v of ['', '1.2', 'v1.2.3', '1.2.3-rc.1', '1.2.3 -X main.x=y', '1.2.3"; id #', '1.2.3\n4.5.6\n', '$(id)']) {
    const r = run(v);
    assert.equal(r.status, 1, JSON.stringify(v));
    assert.match(r.stderr, /VERSION must look like 1\.2\.3/, JSON.stringify(v));
  }
});

test('start.sh accepts a plain VERSION and gets past the version check', () => {
  for (const v of ['2.4.1', '2.4.1\n', '10.20.30\r\n']) {
    const r = run(v);
    assert.doesNotMatch(r.stderr, /VERSION must look like/, JSON.stringify(v));
  }
});

function versionCommand() {
  const cmd = readFileSync(join(here, 'start.cmd'), 'utf8');
  const m = cmd.match(/^for \/f "usebackq delims=" %%v in \(`(powershell [^`]*)`\) do set "VER=%%v"\r?$/m);
  assert.ok(m, 'start.cmd has no for /f line that reads VERSION through PowerShell');
  return m[1];
}

test('start.cmd validates the whole VERSION file once, with any line ending', () => {
  const cmd = readFileSync(join(here, 'start.cmd'), 'utf8');
  assert.doesNotMatch(cmd, /findstr[^\n]*VERSION/);
  assert.doesNotMatch(cmd, /set \/p VER=/);
  const c = versionCommand();
  assert.equal(cmd.match(/ReadAllText\('VERSION'\)/g).length, 1);
  assert.ok(c.includes("-replace '[\\r\\n]+$'"), 'trailing CR/LF is not stripped');
  assert.ok(c.includes("'^[0-9]+\\.[0-9]+\\.[0-9]+$'"), 'no anchored MAJOR.MINOR.PATCH match');
  assert.ok(cmd.indexOf('ReadAllText') < cmd.indexOf('where go'));
  assert.ok(cmd.indexOf('VERSION must look like 1.2.3') < cmd.indexOf('VERSION is empty'));
});

const pwsh = spawnSync('pwsh', ['-NoProfile', '-Command', '1'], { encoding: 'utf8' });
const hasPwsh = !pwsh.error && pwsh.status === 0;

test('start.cmd version command accepts or rejects VERSION as expected', { skip: hasPwsh ? false : 'pwsh is not installed' }, () => {
  // cmd.exe passes the argument as is; here the command string goes to pwsh -Command.
  const command = versionCommand().replace(/^powershell -NoProfile -Command "/, '').replace(/"$/, '');
  const cases = [
    ['2.4.1\n', '2.4.1', 0],
    ['2.4.1\r\n', '2.4.1', 0],
    ['2.4.1', '2.4.1', 0],
    ['2.4.1\n4.5.6\n', 'invalid', 1],
    ['1.2', 'invalid', 1],
    ['v1.2.3', 'invalid', 1],
    ['1.2.3 -X main.x=y', 'invalid', 1],
    ['1. 2.3', 'invalid', 1],
    ['', '', 0],
    ['\n', '', 0],
  ];
  const dir = mkdtempSync(join(tmpdir(), 'ver-'));
  try {
    for (const [content, out, status] of cases) {
      writeFileSync(join(dir, 'VERSION'), content);
      const r = spawnSync('pwsh', ['-NoProfile', '-Command', command], { cwd: dir, encoding: 'utf8' });
      assert.equal(r.stdout.trim(), out, JSON.stringify(content));
      assert.equal(r.status, status, JSON.stringify(content));
    }
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test('start.cmd is checked out with CRLF line endings', () => {
  const text = readFileSync(join(here, 'start.cmd')).toString('latin1');
  assert.ok(text.includes('\r\n'));
  assert.equal(text.replace(/\r\n/g, '').includes('\n'), false, 'a bare LF is left in start.cmd');
});

test('.gitattributes keeps start.cmd CRLF and the shell scripts LF', () => {
  const attrs = readFileSync(join(here, '..', '.gitattributes'), 'utf8');
  assert.match(attrs, /^\*\.cmd text eol=crlf$/m);
  assert.match(attrs, /^\*\.sh text eol=lf$/m);
  assert.match(attrs, /^\*\.command text eol=lf$/m);
  assert.match(attrs, /^VERSION text eol=lf$/m);
});

test('start.cmd hash excludes the same generated files as start.sh', () => {
  const cmd = readFileSync(join(here, 'start.cmd'), 'utf8');
  for (const part of ['public/icons/', 'manifest\\.webmanifest', 'tsbuildinfo', 'next-env']) {
    assert.ok(cmd.includes(part), `start.cmd hash does not mention ${part}`);
  }
});

test('start.cmd needs no PowerShell utility module and ignores an inherited PSModulePath', () => {
  const cmd = readFileSync(join(here, 'start.cmd'), 'utf8');
  assert.match(cmd, /^set "PSModulePath="\r?$/m);
  for (const name of ['Get-FileHash', 'Select-String', 'ConvertFrom-Json']) {
    assert.ok(!cmd.includes(name), `start.cmd uses ${name}`);
  }
});

test('the Windows smoke script exists and calls start.cmd', () => {
  const file = join(here, 'windows-smoke.ps1');
  assert.ok(existsSync(file));
  assert.match(readFileSync(file, 'utf8'), /scripts\\start\.cmd/);
});
