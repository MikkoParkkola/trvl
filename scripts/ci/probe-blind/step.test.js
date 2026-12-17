'use strict';
// Run: node --test scripts/ci/probe-blind/step.test.js  (CI does not run node tests in this repo)
const test = require('node:test');
const assert = require('node:assert');
const probeBlind = require('./step.js');

const BOT = 'github-actions[bot]';

// A recording stand-in for the Octokit client: every call is logged, writes included.
function mockGithub({ issue = null, issues = null, comments = [], failAlert = false } = {}) {
  const calls = [];
  const rec = (name, ret) => async (args) => { calls.push([name, args]); return ret; };
  const github = {
    calls,
    paginate: async (fn, args) => { calls.push(['paginate', args]); return comments; },
    rest: { issues: {
      listForRepo: rec('listForRepo', { data: issues || (issue ? [issue] : []) }),
      listComments: () => {},
      create: rec('create', { data: { number: 77 } }),
      createComment: async (args) => { calls.push(['createComment', args]); if (failAlert && /^A/.test(args.body)) throw new Error('post failed'); return { data: {} }; },
      updateComment: rec('updateComment', { data: {} }),
    } },
  };
  return github;
}

const context = (eventName = 'schedule', fork = false) => ({ eventName, payload: { repository: { fork } }, repo: { owner: 'o', repo: 'r' }, serverUrl: 'https://github.com', runId: 5 });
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
  assert.match(g.calls.find(([n]) => n === 'create')[1].body, /blocked on 3 or 7 observed nights/);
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
  assert.strictEqual(typeof seen, 'string');
  assert.ok(!seen.includes('probe-blind v1'), 'the forged marker must not reach the counter');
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

test('a pull request carrying the label is never the target; the newest real issue is', async () => {
  const state = { id: 9, user: { login: BOT }, body: '<!-- probe-blind v1 {} -->' };
  const g = mockGithub({ issues: [{ number: 9, pull_request: {} }, { number: 3 }], comments: [state] });
  await quiet(() => probeBlind({ github: g, context: context(), env: {}, counter: decision({ alert: 'A', comment: 'S', changed: true }) }));
  const wrote = g.calls.filter(([n]) => n === 'createComment' || n === 'updateComment');
  assert.deepStrictEqual(wrote.map(([, a]) => a.issue_number ?? a.comment_id), [3, 9]);
});

test('a scheduled run in a fork, and a rerun (attempt above 1), write nothing', async () => {
  for (const [ctx, env] of [[context('schedule', true), {}], [context(), { GITHUB_RUN_ATTEMPT: '2' }]]) {
    const g = mockGithub();
    await quiet(() => probeBlind({ github: g, context: ctx, env, counter: decision({ alert: 'A', comment: 'S', changed: true }) }));
    assert.deepStrictEqual(writes(g), []);
  }
});

test('an existing issue with no readable state comment is handed to the counter as unreadable, not as a first night', async () => {
  const g = mockGithub({ issue: { number: 3 }, comments: [] });
  let seen = null;
  await quiet(() => probeBlind({ github: g, context: context(), env: {}, counter: (body) => { seen = body; return decision({ comment: 'S', changed: true })(); } }));
  assert.strictEqual(typeof seen, 'string');
  assert.ok(!seen.includes('probe-blind v1'), seen);
});

test('a failed alert post leaves the state untouched so the next night retries', async () => {
  const state = { id: 9, user: { login: BOT }, body: '<!-- probe-blind v1 {} -->' };
  const g = mockGithub({ issue: { number: 3 }, comments: [state], failAlert: true });
  const out = await quiet(() => probeBlind({ github: g, context: context(), env: {}, counter: decision({ alert: 'A', comment: 'S', changed: true }) }));
  assert.ok(!writes(g).includes('updateComment'));
  assert.ok(out.some((l) => l.includes('::warning::probe-blind: post failed')), out.join('\n'));
});

test('a GitHub error is a warning, never a thrown error', async () => {
  const g = mockGithub();
  g.rest.issues.listForRepo = async () => { throw new Error('boom'); };
  const out = await quiet(() => probeBlind({ github: g, context: context(), env: {}, counter: decision({}) }));
  assert.ok(out.some((l) => l.includes('::warning::probe-blind: boom')), out.join('\n'));
});
