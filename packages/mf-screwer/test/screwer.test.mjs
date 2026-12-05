import assert from 'node:assert/strict';
import test from 'node:test';
import { formatBytes, formatDuration, rewriteRemoteEntry } from '../src/index.js';

test('mf-screwer formatting and remote origin rewrite', () => {
  assert.equal(formatBytes(0), '0 B');
  assert.equal(formatBytes(1536), '1.5 KB');
  assert.equal(formatDuration(42.34), '42.3ms');
  assert.equal(formatDuration(1500), '1.50s');

  // Localhost entry rewrites to LAN IP when served over LAN.
  assert.equal(
    rewriteRemoteEntry('http://localhost:10320/mf/mf-manifest.json', '192.168.1.42'),
    'http://192.168.1.42:10320/mf/mf-manifest.json',
  );
  // Explicit production domain stays untouched.
  assert.equal(
    rewriteRemoteEntry('https://sky.example.com/mf-screwer/mf/mf-manifest.json', 'sky.example.com'),
    'https://sky.example.com/mf-screwer/mf/mf-manifest.json',
  );
  // Relative same-origin path stays untouched.
  assert.equal(
    rewriteRemoteEntry('/mf-screwer/mf/mf-manifest.json', 'sky.example.com'),
    '/mf-screwer/mf/mf-manifest.json',
  );
});
