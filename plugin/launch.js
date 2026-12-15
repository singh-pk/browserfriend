#!/usr/bin/env node
// Starts browserfriend over stdio: the plugin's MCP command and the npm package's bin. The binary is
// BF_BIN if set; otherwise the release pinned in release.json (its URL and each platform's SHA-256),
// downloaded once into ~/.browserfriend/bin/<version>/ and checked against the pinned hash before it
// ever runs. Once a new version is in place, older ones are removed (one still running is left for the
// next update). Arguments are passed on; stdout belongs to MCP, so every message goes to stderr.
'use strict';

const { spawn } = require('node:child_process');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const fail = (message) => {
  process.stderr.write(`browserfriend: ${message}\n`);
  process.exit(1);
};

async function binary() {
  if (process.env.BF_BIN) return process.env.BF_BIN;

  const release = JSON.parse(fs.readFileSync(path.join(__dirname, 'release.json'), 'utf8'));
  const windows = process.platform === 'win32';
  const platform = `${windows ? 'windows' : process.platform}-${{ x64: 'amd64', arm64: 'arm64' }[process.arch]}`;
  const sum = release.sha256[platform];
  if (!sum) fail(`no release for ${platform}; install with: go install github.com/singh-pk/browserfriend/cmd/browserfriend@latest, then set BF_BIN`);

  const executable = path.join(os.homedir(), '.browserfriend', 'bin', release.version, windows ? 'browserfriend.exe' : 'browserfriend');
  if (fs.existsSync(executable)) return executable;

  const name = `browserfriend-${platform}${windows ? '.exe' : ''}`;
  process.stderr.write(`browserfriend: downloading ${release.version} for ${platform}\n`);
  const response = await fetch(release.url + name);
  if (!response.ok) fail(`download of ${release.url + name} failed: ${response.status}`);
  const data = Buffer.from(await response.arrayBuffer());
  const got = crypto.createHash('sha256').update(data).digest('hex');
  if (got !== sum) fail(`${name} has SHA-256 ${got}, not the pinned ${sum}: not running it`);

  fs.mkdirSync(path.dirname(executable), { recursive: true });
  const temporary = `${executable}.${process.pid}.tmp`;
  fs.writeFileSync(temporary, data, { mode: 0o755 });
  fs.renameSync(temporary, executable);

  const bin = path.dirname(path.dirname(executable));
  for (const old of fs.readdirSync(bin)) {
    if (old !== release.version) {
      try {
        fs.rmSync(path.join(bin, old), { recursive: true });
      } catch {}
    }
  }

  return executable;
}

binary().then(
  (executable) => {
    // BF_LAUNCHER tells browserfriend setup that this copy came from npm, so clients should start it with npx.
    const child = spawn(executable, process.argv.slice(2), { stdio: 'inherit', windowsHide: true, env: { ...process.env, BF_LAUNCHER: 'node' } });
    for (const signal of ['SIGINT', 'SIGTERM', 'SIGHUP']) process.on(signal, () => child.kill(signal));
    child.on('error', (err) => fail(`${executable} could not start: ${err.message}`));
    child.on('exit', (code, signal) => process.exit(code ?? 128 + (os.constants.signals[signal] || 0)));
  },
  (err) => fail(err.message)
);
