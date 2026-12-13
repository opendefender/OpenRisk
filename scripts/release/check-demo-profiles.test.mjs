// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, writeFileSync, mkdirSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import {
  demoSettings, isOff, checkProfiles, checkNotEmbedded, fixtureCopies,
  PRODUCTION_PROFILES,
} from './check-demo-profiles.mjs';

// A throwaway repository holding the three production profiles, demo-free.
function repo(overrides = {}) {
  const root = mkdtempSync(join(tmpdir(), 'demo-profiles-'));
  const files = {
    'helm/values-prod.yaml': 'backend:\n  env:\n    ENVIRONMENT: "production"\n',
    'helm/openrisk/values.yaml': 'backend:\n  env:\n    LOG_LEVEL: info\n',
    'deploy/selfhost/docker-compose.yml': 'services:\n  backend:\n    environment:\n      APP_ENV: production\n',
    'backend/Dockerfile': 'FROM golang AS b\nCOPY backend/ .\nCOPY migrations/ /app/migrations/\n',
    'backend/Dockerfile.dockerignore': '*\n!backend/\n!migrations/\n',
    'backend/pkg/cti/embed.go': 'package cti\n//go:embed data/mitre_attack.json\nvar b []byte\n',
    'frontend/Dockerfile': 'FROM node\nCOPY package*.json ./\nCOPY . .\n',
    ...overrides,
  };
  for (const [p, body] of Object.entries(files)) {
    mkdirSync(join(root, p, '..'), { recursive: true });
    writeFileSync(join(root, p), body);
  }
  return root;
}

test('the real repository holds the policy', () => {
  assert.deepEqual(checkProfiles(), []);
  assert.deepEqual(checkNotEmbedded(), []);
});

test('demo-free profiles pass', () => {
  assert.deepEqual(checkProfiles(repo()), []);
  assert.deepEqual(checkNotEmbedded(repo()), []);
});

test('a production profile setting DEMO_MODE to true fails, in every shape', () => {
  const shapes = {
    'helm/values-prod.yaml': 'backend:\n  env:\n    DEMO_MODE: "true"\n',
    'helm/openrisk/values.yaml': 'backend:\n  env:\n    DEMO_MODE: TRUE   # for the demo\n',
    'deploy/selfhost/docker-compose.yml': 'services:\n  backend:\n    environment:\n      - DEMO_MODE=true\n',
  };
  for (const [p, body] of Object.entries(shapes)) {
    const problems = checkProfiles(repo({ [p]: body }));
    assert.equal(problems.length, 1, `${p}: ${problems}`);
    assert.match(problems[0], new RegExp(`^${p.replace(/\./g, '\\.')}:\\d+: DEMO_MODE`));
  }
});

test('an interpolated or secret-sourced DEMO_MODE fails: the .env must not hold the switch', () => {
  const compose = 'services:\n  backend:\n    environment:\n      DEMO_MODE: ${DEMO_MODE:-false}\n';
  assert.equal(checkProfiles(repo({ 'deploy/selfhost/docker-compose.yml': compose })).length, 1);
  const k8s = 'env:\n  - name: DEMO_MODE\n    valueFrom:\n      secretKeyRef: { name: x, key: y }\n';
  assert.equal(checkProfiles(repo({ 'helm/values-prod.yaml': k8s })).length, 1);
});

test('a Kubernetes name/value pair is read', () => {
  assert.deepEqual(demoSettings('env:\n  - name: DEMO_MODE\n    value: "true"\n'), [{ line: 2, value: 'true' }]);
  assert.deepEqual(demoSettings('env:\n  - name: "DEMO_MODE"\n    value: "false"\n'), [{ line: 2, value: 'false' }]);
});

test('omitting DEMO_MODE or setting it to false passes', () => {
  for (const v of ['false', '"false"', "'False'", '', '~', 'null']) {
    const body = `backend:\n  env:\n    DEMO_MODE: ${v}\n`;
    assert.deepEqual(checkProfiles(repo({ 'helm/values-prod.yaml': body })), [], v);
  }
  assert.ok(isOff('false'));
  assert.ok(!isOff('1'), 'only a literal false is off; "1" is unknown, so it fails');
});

test('a commented-out DEMO_MODE is not a setting', () => {
  assert.deepEqual(demoSettings('    # DEMO_MODE: "true"\n'), []);
});

test('a moved production profile fails rather than passing silently', () => {
  const root = repo();
  const problems = checkProfiles(root, [...PRODUCTION_PROFILES, 'helm/gone.yaml']);
  assert.equal(problems.length, 1);
  assert.match(problems[0], /helm\/gone\.yaml: production profile not found/);
});

test('a Dockerfile copying dev/ or the fixtures fails', () => {
  assert.deepEqual(fixtureCopies('COPY dev/fixtures/ /app/dev/fixtures/\n'), [1]);
  assert.deepEqual(fixtureCopies('COPY --chown=1:1 backend/ dev/ /app/\n'), [1]);
  assert.deepEqual(fixtureCopies('ADD ./fixtures /x\n'), [1]);
  assert.deepEqual(fixtureCopies('COPY backend/ .\nCOPY migrations/ /m/\n'), []);
  const problems = checkNotEmbedded(repo({ 'backend/Dockerfile': 'FROM x\nCOPY dev/fixtures/demo.json /app/\n' }));
  assert.equal(problems.length, 1);
  assert.match(problems[0], /^backend\/Dockerfile:2:/);
});

test('the root Dockerfile copying the whole repository fails; the frontend one, built from frontend/, does not', () => {
  assert.equal(checkNotEmbedded(repo({ Dockerfile: 'FROM x\nCOPY . /src\n' })).length, 1);
  assert.deepEqual(checkNotEmbedded(repo()), []);
});

test('a backend build context that lets dev/ in fails', () => {
  assert.equal(checkNotEmbedded(repo({ 'backend/Dockerfile.dockerignore': '*\n!backend/\n!dev/fixtures/\n' })).length, 1);
  assert.equal(checkNotEmbedded(repo({ 'backend/Dockerfile.dockerignore': 'backend/tests/\n' })).length, 1);
});

test('a go:embed of a demo fixture fails', () => {
  const problems = checkNotEmbedded(repo({ 'backend/internal/x/x.go': 'package x\n//go:embed fixtures/demo.json\nvar b []byte\n' }));
  assert.equal(problems.length, 1);
  assert.match(problems[0], /^backend\/internal\/x\/x\.go:2: embeds demo fixtures/);
});
