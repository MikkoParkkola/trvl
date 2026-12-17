'use strict';
// Posts what scripts/ci/probe-blind decided; all counting lives in that Go command.
// This file only finds the standing issue and the bot's state comment, calls the
// counter and writes what it returns. It never throws: a failure is a ::warning::
// annotation, so the nightly job stays green and the broken step stays visible.
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const LABEL = 'probe-blind';
const MARKER = '<!-- probe-blind v';
const BOT = 'github-actions[bot]';

// goCounter runs the Go command; stateBody is the state comment text, or null when
// there is none yet.
function goCounter(stateBody, date) {
  const args = ['run', './scripts/ci/probe-blind', '-date', date, '-nights', 'probe-nights.txt'];
  if (stateBody !== null) {
    const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'probe-blind-')), 'state.md');
    fs.writeFileSync(file, stateBody);
    args.push('-state', file);
  }
  const lines = execFileSync('go', args, { encoding: 'utf8' }).trim().split('\n');
  return JSON.parse(lines[lines.length - 1]);
}

async function probeBlind({ github, context, env = process.env, counter = goCounter, now = new Date() }) {
  const say = (m) => console.log(m);
  const { owner, repo } = context.repo;
  // Only the schedule of the real repository, first attempt, writes. A manual run, a fork,
  // a rerun (the same night is already counted) and PROBE_BLIND_DRY_RUN print instead.
  const fork = !!(context.payload && context.payload.repository && context.payload.repository.fork);
  const rerun = Number(env.GITHUB_RUN_ATTEMPT || 1) > 1;
  const dry = env.PROBE_BLIND_DRY_RUN === 'true' || context.eventName !== 'schedule' || fork || rerun;
  try {
    // Open and closed issues alike: a human closing it means "seen", not "reset". The
    // issues API also lists pull requests, so take the newest item that is not one.
    const found = await github.rest.issues.listForRepo({ owner, repo, state: 'all', labels: LABEL, sort: 'created', direction: 'desc', per_page: 30 });
    let issue = found.data.find((i) => !i.pull_request);
    let stateComment = null;
    if (issue) {
      const comments = await github.paginate(github.rest.issues.listComments, { owner, repo, issue_number: issue.number, per_page: 100 });
      const mine = comments.filter((c) => c.user && c.user.login === BOT && c.body.includes(MARKER));
      if (mine.length > 1) {
        say(`::warning::probe-blind: issue #${issue.number} has ${mine.length} state comments from the bot; delete the extras (counting is paused)`);
        return;
      }
      stateComment = mine[0] || null;
    }
    // An existing issue with no readable bot state comment is not a first night: the
    // counter gets text without a marker, so it restarts with a warning and a note.
    const stateBody = stateComment ? stateComment.body : (issue ? 'state comment missing' : null);
    const d = counter(stateBody, now.toISOString().slice(0, 10));
    d.warnings.forEach(say);
    if (!d.changed && !d.alert) return say('probe-blind: nothing to write');
    if (dry) return say(`probe-blind (dry run, no GitHub writes)\nalert: ${d.alert || '(none)'}\nstate comment:\n${d.comment}`);

    if (!issue) {
      issue = (await github.rest.issues.create({ owner, repo, title: 'Probes that keep skipping (probe-blind)', labels: [LABEL],
        body: 'Kept by the nightly live-probe run. One comment below holds the counts; a new comment appears when a probe has skipped as blocked 3 or 7 nights in a row, or recovers.' })).data;
    }
    const run = `${context.serverUrl}/${owner}/${repo}/actions/runs/${context.runId}`;
    // The alert first: if it fails the state stays put and tomorrow reaches the same threshold again.
    if (d.alert) await github.rest.issues.createComment({ owner, repo, issue_number: issue.number, body: `${d.alert}\n\nRun: ${run}` });
    if (d.changed && stateComment) await github.rest.issues.updateComment({ owner, repo, comment_id: stateComment.id, body: d.comment });
    else if (d.changed) await github.rest.issues.createComment({ owner, repo, issue_number: issue.number, body: d.comment });
  } catch (err) {
    say(`::warning::probe-blind: ${err.message}`);
  }
}

module.exports = probeBlind;
module.exports.goCounter = goCounter;
