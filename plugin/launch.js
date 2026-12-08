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

const fail = (msg) => {
  process.stderr.write(`browserfriend: ${msg}\n`);
  process.exit(1);
};

async function binary() {
  if (process.env.BF_BIN) return process.env.BF_BIN;
  const rel = JSON.parse(fs.readFileSync(path.join(__dirname, 'release.json'), 'utf8'));
  const win = process.platform === 'win32';
  const platform = `${win ? 'windows' : process.platform}-${{ x64: 'amd64', arm64: 'arm64' }[process.arch]}`;
  const sum = rel.sha256[platform];
  if (!sum) fail(`no release for ${platform}; install with: go install github.com/singh-pk/browserfriend/cmd/browserfriend@latest, then set BF_BIN`);
  const exe = path.join(os.homedir(), '.browserfriend', 'bin', rel.version, win ? 'browserfriend.exe' : 'browserfriend');
  if (fs.existsSync(exe)) return exe;
  const name = `browserfriend-${platform}${win ? '.exe' : ''}`;
  process.stderr.write(`browserfriend: downloading ${rel.version} for ${platform}\n`);
  const res = await fetch(rel.url + name);
  if (!res.ok) fail(`download of ${rel.url + name} failed: ${res.status}`);
  const data = Buffer.from(await res.arrayBuffer());
  const got = crypto.createHash('sha256').update(data).digest('hex');
  if (got !== sum) fail(`${name} has SHA-256 ${got}, not the pinned ${sum}: not running it`);
  fs.mkdirSync(path.dirname(exe), { recursive: true });
  const tmp = `${exe}.${process.pid}.tmp`;
  fs.writeFileSync(tmp, data, { mode: 0o755 });
  fs.renameSync(tmp, exe);
  const bin = path.dirname(path.dirname(exe));
  for (const old of fs.readdirSync(bin)) {
    if (old !== rel.version) {
      try {
        fs.rmSync(path.join(bin, old), { recursive: true });
      } catch {}
    }
  }
  return exe;
}

binary().then(
  (exe) => {
    const child = spawn(exe, process.argv.slice(2), { stdio: 'inherit', windowsHide: true });
    for (const sig of ['SIGINT', 'SIGTERM', 'SIGHUP']) process.on(sig, () => child.kill(sig));
    child.on('error', (err) => fail(`${exe} could not start: ${err.message}`));
    child.on('exit', (code, signal) => process.exit(code ?? 128 + (os.constants.signals[signal] || 0)));
  },
  (err) => fail(err.message)
);
