# MIK-6568 carryover from trvl PR #966 (usage client)

Source: trvl PR #966 round-2 review and design review, 2026-12-11. team-lead
ruled identity hardening out of #966 and into MIK-6568, as its own PR on top
of #966 that reuses #966's verified-root helpers (stateRoot, readChecked,
writeAtomic, lockIn).

Design: nab-lanes/pr966-r2-design.md, sections 6.0 (threat model), 6.1 M1'
(~/.revaluator), M2' (machine-id anyLinks), 6.2 (identity transaction), M6
(heartbeat reserveSlot), and the RED list in 6.4.
REDs + compat tests: local branch feat/mik-6568-identity at a6c61d49, file
internal/telemetry/round2_red_test.go. Tests: TestRED_InstallIdentity*,
TestRED_HeartbeatNotSentWhenTheSlotCannotBeRecorded,
TestRED_MachineIDNeverCreatesTheRevaluatorDir,
TestRED_HeartbeatSkipsAGroupWritableStateDir,
TestCompat_HeartbeatWorksThroughAnOwnedSymlink,
TestCompat_MachineIDKeepsAWinnerWithTwoLinks. Seams they need are in d1ad434e
(testHookAfterMint, the readStateLinks read hook, the installID lock hook).
#966 removed them in 231f5d68.
Old tests the fix must update, because they pin behaviour the design changes:
TestInstallIdentity_UnsavedIDKeepsTheDay (6.2: an unsaved id returns "") and
TestMachineID_StableAndPersisted (M1': ~/.revaluator is never created).

## A. GPT design delta review gpt-20261211T022253Z-88267: findings 1, 3, 4, 5, 6, 12, 13 (verbatim)

FINDING
what: The install lock serializes writers, but separate ID and date writes can leave a new ID paired with the old date after a failed write or process exit.
where: DESIGN
class: BLOCKING
crit: CRITICAL
prob: POSSIBLE
gate: NOW
impact: Incorrect install dates persist in telemetry.
fix: Invalidate the stale date before publishing the replacement ID and recover a missing date from that ID’s persisted modification time.
END

FINDING
what: M2′ accepts any multiply linked machine-id file, including the accidental backup hard links that Section 6.0 says the design guards against.
where: DESIGN
class: BLOCKING
crit: CRITICAL
prob: POSSIBLE
gate: NOW
impact: A user’s linked secret can be uploaded as machine_id.
fix: Return the elected ID to the process that published it, and have other readers omit machine_id while the file has multiple links without replacing it.
END

FINDING
what: Preserving the two-link election winner leaves the existing rename fallback able to overwrite another process’s repair of a corrupt machine-id.
where: internal/telemetry/heartbeat.go:391
class: BLOCKING
crit: CRITICAL
prob: POSSIBLE
gate: NOW
impact: Products sharing one machine can report different machine IDs.
fix: Coordinate repair through a protocol shared by the writers, or omit machine_id when repair cannot safely elect a single winner.
END

FINDING
what: Section 6 leaves the machine-id repair path without a disposition for transient reads, so the existing fallback can replace a valid ID it temporarily cannot read.
where: internal/telemetry/heartbeat.go:388
class: BLOCKING
crit: CRITICAL
prob: POSSIBLE
gate: NOW
impact: A temporary filesystem error can permanently change a shared machine ID.
fix: Omit machine_id on a transient read and reserve repair for definitively invalid state.
END

FINDING
what: The mixed-version concurrency claim omits legacy heartbeat senders, which still check and stamp without taking heartbeat.lock.
where: internal/telemetry/heartbeat.go:110
class: BLOCKING
crit: MEDIUM
prob: POSSIBLE
gate: NOW
impact: Mixed-version invocations can dispatch duplicate heartbeats.
fix: Document the legacy heartbeat residual alongside the install identity residual and state which binaries participate in the reservation guarantee.
END

FINDING
what: The stale-date RED does not force the interleaving or partial write it is intended to catch, so an ordinary mint passes on the baseline.
where: internal/telemetry/heartbeat.go:227
class: BLOCKING
crit: MEDIUM
prob: CERTAIN
gate: NOW
impact: The test can pass while identity and date remain inconsistent under failure.
fix: Force an interruption between ID publication and date update, then reopen the state and assert that the old date cannot be returned with the new ID.
END
Lane note: the RED actually written (TestRED_InstallIdentityNewIDNeverPairsWithTheOldDay, on feat/mik-6568-identity) does force the interleaving, via testHookAfterMint, and fails on base. The partial-write/process-exit half is not covered.

FINDING
what: The design schedules machine-id publication and temp cleanup in ~/.revaluator while leaving that external directory’s write policy open.
where: DESIGN
class: BLOCKING
crit: MEDIUM
prob: CERTAIN
gate: NOW
impact: trvl can modify shared state whose ownership contract is unresolved.
fix: Resolve the write policy before RED and apply it explicitly to minting, repair, and cleanup.
END
Owner ruling since (team-lead 2026-12-11): never create ~/.revaluator; when it exists, the election keeps writing inside it as today.

## F. muse design delta review muse-20261211T022453Z-24019: out-of-scope findings (verbatim)

FINDING
what: The `anyLinks` rule for machine-id permits reading and sending content from a hard-linked file, although a linked winner could instead be treated as transient and omitted without replacing it.
where: DESIGN
class: BLOCKING
crit: HIGH
prob: UNLIKELY
gate: NOW
impact: linked secret content may be disclosed as machine_id
fix: Classify machine-id link counts above one as transient, omit machine_id for that run, and never read, send, or replace the linked file.
END

FINDING
what: The install identity transaction writes install-id before install-date, so a crash or failed date write leaves a valid new id permanently paired with the previous install date.
where: DESIGN
class: BLOCKING
crit: MEDIUM
prob: POSSIBLE
gate: NOW
impact: users receive a new install identity with corrupted install-date analytics
fix: On the mint path, write and verify the new install-date before publishing the new install-id and return no identity if either write fails.
END

FINDING (identity half carried; the reserveSlot half stays in #966 as D7)
what: `reserveSlot` and the kept-id install-date path do not specify how transient stamp or date read errors differ from invalid or missing values.
where: DESIGN
class: BLOCKING
crit: MEDIUM
prob: POSSIBLE
gate: NOW
impact: telemetry may duplicate sends or overwrite valid stamps and dates after transient failures
fix: Specify that transient stamp and date reads abort without writing or dispatching, while only missing or invalid values may be replaced.
END

FINDING
what: The revaluator temp sweep assumes `writeAtomic` writes machine-id, while the preserved machine-id election requires exclusive link semantics rather than replacement by rename.
where: DESIGN
class: BLOCKING
crit: MEDIUM
prob: POSSIBLE
gate: NOW
impact: implementers may destabilize machine identity or leave election temp files unswept
fix: State that machine-id publication remains outside `writeAtomic`, limit the temp sweep to roots actually using it, and specify election temp cleanup separately.
END

FINDING
what: The revaluator disposition is marked fixed while the design leaves unresolved whether trvl may write inside that external directory at all.
where: DESIGN
class: BLOCKING
crit: MEDIUM
prob: CERTAIN
gate: NOW
impact: implementation may violate the external directory ownership contract
fix: Record the owner ruling on revaluator writes before implementation and change the disposition from fixed to open until then.
END

FINDING
what: The post-lock identity check narrows but does not eliminate lock-name replacement after the check, yet the disposition records the swap issue as fully fixed.
where: DESIGN
class: BLOCKING
crit: LOW
prob: UNLIKELY
gate: LATER
impact: accidental lock replacement during a critical section may permit duplicate work
fix: Reword the disposition as fixed for trvl-controlled behavior with an explicit residual for external replacement after the post-lock check.
END

FINDING
what: Mixed old and new binaries remain able to bypass the new heartbeat reservation and disturb the locked identity read, beyond the narrower pre-PR mint residual currently named.
where: DESIGN
class: BLOCKING
crit: LOW
prob: POSSIBLE
gate: LATER
impact: mixed-version users may see duplicate heartbeats or identity churn during upgrades
fix: Record mixed-version heartbeat and identity interference as one upgrade residual with the same expiry as the existing pre-PR mint residual.
END

## G. What stays in #966 for identity
installID keeps its lock with muse's rule (re-read under the lock only when the first read found no file; a present-but-rejected file gets a fresh id), and the third-file-swap RED stays in #966. Everything else in this file is MIK-6568.

## B. GPT design review gpt-20261211T021527Z-92620 (verbatim, identity items)

FINDING
what: G1 bases the install-ID decision on a read outside the lock, so a miss can admit a planted ID and a rejection can cause a second process to overwrite a successful repair.
where: DESIGN
class: BLOCKING
crit: CRITICAL
prob: POSSIBLE
gate: NOW
impact: Local secrets uploaded as IDs or queued usage orphaned after concurrent repair
fix: Take a stable lock before the single authoritative read and hold it through publication of any replacement.
END

FINDING
what: G1 treats a transient install-ID read failure as authorization to replace the persisted identity.
where: DESIGN
class: BLOCKING
crit: CRITICAL
prob: POSSIBLE
gate: NOW
impact: Temporary filesystem failures can reset valid installs and strand queued usage
fix: Keep the existing identity untouched on transient errors and omit it for that attempt.
END

FINDING
what: Applying M2 to the existing machine-ID election rejects the winner while its staging hard link still exists and allows a competing process to replace it.
where: internal/telemetry/heartbeat.go:373
class: BLOCKING
crit: CRITICAL
prob: POSSIBLE
gate: NOW
impact: Concurrent launches can report conflicting machine IDs for the same device
fix: Publish the initial machine ID with an atomic no-replace operation that leaves one link, and preserve the winner on collision.
END

FINDING
what: The install-ID flow can return a newly minted value even when publication fails.
where: internal/telemetry/heartbeat.go:325
class: BLOCKING
crit: CRITICAL
prob: POSSIBLE
gate: NOW
impact: Heartbeats and queued snapshots can carry an identity that later sends cannot recover
fix: Return a newly minted ID only after its write succeeds.
END

FINDING
what: The design leaves install-date updates outside the install-ID transaction, so a new ID can be paired with the previous install's date.
where: internal/telemetry/heartbeat.go:227
class: BLOCKING
crit: CRITICAL
prob: POSSIBLE
gate: NOW
impact: Heartbeats can silently assign new installs to the wrong cohort
fix: Bind the creation day to the verified ID and ignore a stored day that belongs to a different ID.
END

FINDING
what: The heartbeat still checks and records its daily slot in separate operations and can dispatch even when recording the slot fails.
where: internal/telemetry/heartbeat.go:110
class: BLOCKING
crit: HIGH
prob: POSSIBLE
gate: BEFORE-DEPLOY
impact: Concurrent CLI invocations or an unwritable timestamp can send duplicate daily heartbeats
fix: Reserve the heartbeat slot under a stable lock and dispatch only after the reservation succeeds.
END

## C. muse design review muse-20261211T021527Z-92928 (verbatim, identity items)

FINDING
what: G1 mints and overwrites a fresh install-id on any rejected first read, including transient M2 errors such as EMFILE or EIO that leave the existing valid id unread.
where: DESIGN
class: BLOCKING
crit: MEDIUM
prob: POSSIBLE
gate: NOW
impact: install identity churns and prior telemetry history splits for that install
fix: Mint only on fs.ErrNotExist or errInvalid and return an empty id without writing on any transient error.
END
FINDING
what: M1 gives no per-root failure scope and applies MkdirAll to the read-only external ~/.revaluator root, so trvl creates that directory itself and a non-conforming one may disable all telemetry instead of only machine_id.
where: DESIGN
class: BLOCKING
crit: LOW
prob: POSSIBLE
gate: NOW
impact: heartbeat and usage lost, or an unwanted directory created, on machines whose revaluator state differs
fix: Open the machine-id root without MkdirAll and degrade any failure there to omitting machine_id only.
END

## D. Round-2 code review of #966 at 712e92fd (as relayed by team-lead)
- muse F1 CRITICAL POSSIBLE NOW, heartbeat.go:317: the locked re-read in installID accepts a third hard-linked secret swapped in after the first read, if its other name is removed before the re-read and its content differs from the rejected id. Impact: a 32-hex secret is sent as install_id. Fix: accept a locked re-read only when the first read found the file ABSENT; mint a fresh id whenever a present file was rejected for any reason.
- muse F3 CRITICAL UNLIKELY LATER, heartbeat.go:276: readStateLinks counts links after opening, so unlinking the other name between open and count makes a hard-linked file look sole-named. Lane finding: on unix the count already comes from the pre-open Lstat bound by SameFile (links_unix.go:15). Only Windows counts on the handle (links_windows.go:15); record that as a residual.
- GPT G1 CRIT POSSIBLE NOW, heartbeat.go:317: the locked re-read accepts a foreign 32-hex value once that file has one link. Fix: read and mint IDs under the lock in an owner-protected state dir, and verify that boundary before trusting a value. (= muse F1)
- GPT G5 CRIT UNLIKELY NOW, heartbeat.go:315: install-ID creation falls back to an unlocked write when the lock fails. Fix: don't touch the identity; skip telemetry.

## E. Owner rulings that carry over
- ~/.revaluator: never create it. When it exists, the machine-id election keeps writing inside it as today. A failure there drops only machine_id.
- Transient read error on install-id: no mint, no id this run (lead ruling).
- Threat model (design 6.0): defend against other users and against accidents
  or benign concurrency between trvl processes; a malicious same-uid process is
  out of model.
