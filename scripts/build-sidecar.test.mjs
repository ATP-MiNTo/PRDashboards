import assert from 'node:assert/strict';
import { test } from 'node:test';
import { goBuildArgs, goTarget, hostTriple, sidecarName } from './build-sidecar.mjs';

test('target triples map to GOOS and GOARCH', () => {
  assert.deepEqual(goTarget('x86_64-pc-windows-msvc'), { goos: 'windows', goarch: 'amd64' });
  assert.deepEqual(goTarget('aarch64-pc-windows-msvc'), { goos: 'windows', goarch: 'arm64' });
  assert.deepEqual(goTarget('aarch64-apple-darwin'), { goos: 'darwin', goarch: 'arm64' });
  assert.deepEqual(goTarget('x86_64-apple-darwin'), { goos: 'darwin', goarch: 'amd64' });
  assert.deepEqual(goTarget('x86_64-unknown-linux-gnu'), { goos: 'linux', goarch: 'amd64' });
  assert.deepEqual(goTarget('aarch64-unknown-linux-gnu'), { goos: 'linux', goarch: 'arm64' });
});

test('an unknown triple is an error', () => {
  for (const t of ['', 'riscv64-unknown-linux-gnu', 'x86_64-unknown-freebsd', 'constructor']) {
    assert.throws(() => goTarget(t), /no Go build/, t);
  }
});

test('the sidecar file name carries the triple and .exe on Windows only', () => {
  assert.equal(sidecarName('x86_64-pc-windows-msvc'), 'prdash-x86_64-pc-windows-msvc.exe');
  assert.equal(sidecarName('aarch64-apple-darwin'), 'prdash-aarch64-apple-darwin');
  assert.equal(sidecarName('x86_64-unknown-linux-gnu'), 'prdash-x86_64-unknown-linux-gnu');
});

test('the host triple is read from rustc -vV', () => {
  const text = 'rustc 1.97.0 (abc 2026-07-07)\nbinary: rustc\nhost: x86_64-unknown-linux-gnu\nrelease: 1.97.0\n';
  assert.equal(hostTriple(text), 'x86_64-unknown-linux-gnu');
  assert.equal(hostTriple('host: aarch64-apple-darwin\r\n'), 'aarch64-apple-darwin');
  assert.throws(() => hostTriple('nothing'), /host/);
});

test('go build gets the release flags', () => {
  assert.deepEqual(goBuildArgs('2.12.0', '/o/prdash'), [
    'build',
    '-trimpath',
    '-ldflags',
    '-X main.version=2.12.0',
    '-o',
    '/o/prdash',
    './cmd/prdash',
  ]);
});
