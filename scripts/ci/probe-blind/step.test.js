'use strict';
// Run: node --test scripts/ci/probe-blind/step.test.js  (CI does not run node tests in this repo)
const test = require('node:test');
const assert = require('node:assert');
const probeBlind = require('./step.js');

const BOT = 'github-actions[bot]';

// A recording stand-in for the Octokit client: every call is logged, writes included.
function mockGithub({ issue = null, comments = [] } = {}) {
  const calls = [];
  const rec = (name, ret) => async (args) => { calls.push([name, args]); return ret; };
  const github = {
    calls,
    paginate: async (fn, args) => { calls.push(['paginate', args]); return comments; },
    rest: { issues: {
      listForRepo: rec('listForRepo', { data: issue ? [issue] : [] }),
      listComments: () => {},
      create: rec('create', { data: { number: 77 } }),
      createComment: rec('createComment', { data: {} }),
      updateComment: rec('updateComment', { data: {} }),
    } },
  };
  return github;
}

const context = (eventName = 'schedule') => ({ eventName, repo: { owner: 'o', repo: 'r' }, serverUrl: 'https://github.com', runId: 5 });
const decision = (d) => () => ({ comment: '', alert: '', changed: false, warnings: [], ...d });
const writes = (g) => g.calls.filter(([n]) => ['create', 'createComment', 'updateComment'].includes(n)).map(([n]) => n);
const quiet = async (fn) => { const log = console.log; const out = []; console.log = (m) => out.push(String(m)); try { await fn(); } finally { console.log = log; } return out; };

test('a quiet night creates no issue and writes nothing', async () => {
  const g = mockGithub();
  await quiet(() => probeBlind({ github: g, context: context(), env: {}, counter: decision({}) }));
  assert.deepStrictEqual(writes(g), []);
});

test('the alert is posted before the state is saved; the first night creates the issue once', async () => {
  const g = mockGithub();
  await quiet(() => probeBlind({ github: g, context: context(), env: {}, counter: decision({ alert: 'A', comment: 'S', changed: true }) }));
  assert.deepStrictEqual(writes(g), ['create', 'createComment', 'createComment']);
  assert.match(g.calls.find(([n]) => n === 'createComment')[1].body, /^A\n\nRun: https:\/\/github.com\/o\/r\/actions\/runs\/5/);
});

test('a closed issue is reused, never reopened or duplicated; the state comment is edited in place', async () => {
  const state = { id: 9, user: { login: BOT }, body: '<!-- probe-blind v1 {} -->' };
  const g = mockGithub({ issue: { number: 3, state: 'closed' }, comments: [state] });
  await quiet(() => probeBlind({ github: g, context: context(), env: {}, counter: decision({ comment: 'S2', changed: true }) }));
  assert.deepStrictEqual(writes(g), ['updateComment']);
  assert.strictEqual(g.calls.find(([n]) => n === 'listForRepo')[1].state, 'all');
});

test('a marker comment from anyone but the bot is ignored', async () => {
  const forged = { id: 4, user: { login: 'someone' }, body: '<!-- probe-blind v1 {} -->' };
  const g = mockGithub({ issue: { number: 3 }, comments: [forged] });
  let seen = 'unset';
  await quiet(() => probeBlind({ github: g, context: context(), env: {}, counter: (body) => { seen = body; return decision({ comment: 'S', changed: true })(); } }));
  assert.strictEqual(seen, null);
  assert.deepStrictEqual(writes(g), ['createComment']);
});

test('two state comments from the bot pause counting with a warning and write nothing', async () => {
  const a = { id: 1, user: { login: BOT }, body: '<!-- probe-blind v1 {} -->' };
  const g = mockGithub({ issue: { number: 3 }, comments: [a, { ...a, id: 2 }] });
  const out = await quiet(() => probeBlind({ github: g, context: context(), env: {}, counter: decision({ alert: 'A', changed: true, comment: 'S' }) }));
  assert.deepStrictEqual(writes(g), []);
  assert.ok(out.some((l) => l.startsWith('::warning::probe-blind:')), out.join('\n'));
});

test('dry run, and any run that is not the schedule, prints the decision and writes nothing', async () => {
  for (const [ev, env] of [['schedule', { PROBE_BLIND_DRY_RUN: 'true' }], ['workflow_dispatch', {}]]) {
    const g = mockGithub();
    const out = await quiet(() => probeBlind({ github: g, context: context(ev), env, counter: decision({ alert: 'ALERT', comment: 'STATE', changed: true, warnings: ['::warning::probe-blind: w'] }) }));
    assert.deepStrictEqual(writes(g), [], ev);
    const text = out.join('\n');
    assert.match(text, /dry run/); assert.match(text, /ALERT/); assert.match(text, /::warning::probe-blind: w/);
  }
});

test('a GitHub error is a warning, never a thrown error', async () => {
  const g = mockGithub();
  g.rest.issues.listForRepo = async () => { throw new Error('boom'); };
  const out = await quiet(() => probeBlind({ github: g, context: context(), env: {}, counter: decision({}) }));
  assert.ok(out.some((l) => l.includes('::warning::probe-blind: boom')), out.join('\n'));
});
