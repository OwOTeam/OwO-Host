---
name: owo-host-release
description: Release OwO! Host from start to finish - commit finished work, run the release gate, date the changelogs, package and sign, push main, tag, publish the GitHub release and compare what was published. Use it when the user asks to 发布, 发版, 出新版本, 打 tag, 推送更新, "release", "publish a version" or "ship it" in this repository, and to finish a release that stopped halfway. Not for deploying to a server, publishing the wiki, or an ordinary commit without a release.
---

# Releasing OwO! Host

`scripts/release.py` does the mechanical steps and refuses when something is off. You do what needs judgement: which work goes in, the commit messages, the version, the notes, and asking the user. Do not replace a step of the script with hand-typed `git push`, `git tag` or `gh release`; if the script is wrong, fix the script.

Load `owo-host-dev` too when anything has to be committed first: its commit and documentation rules apply.

## Steps

1. **Look.** `python3 scripts/release.py status` shows unpushed commits, uncommitted files, the unreleased notes and the next version. Several sessions share this checkout: find out whose the uncommitted files and unpushed commits are. If any are not from this conversation and the user has not named them, ask before including them.
2. **Commit the finished work.** Stage by path, never `git add -A`. English Conventional Commits, one per topic, no AI attribution (publish refuses it). Documents belong to the commit of their change. Unfinished work stays out; the script needs a clean tree, so ask the user what to do with it rather than stashing it.
3. **Read the notes.** The unreleased sections of `docs/CHANGELOG.md` and `docs/CHANGELOG.zh-CN.md` become the release notes. Compare them with `git log <last tag>..HEAD`: every change a user can notice is there, in both languages, in plain words. In both `docs/PLAN*.md`, add the version to the milestones it releases and keep open acceptance marked as open. Commit corrections.
4. **Gate.** `python3 scripts/release.py check` builds, then runs the Go checks, all browser tests, govulncheck and npm audit. It takes about five minutes: run it in the background. `skip markdown` means this machine's Node cannot read TypeScript; mention it in the report. To repeat a few browser tests, name them: `check dns admin`; finish with a full run if code changed after the last one. A failure stops the release. Compare with the last tag before calling it old, and tell the user; never publish past it on your own.
5. **Version.** Take the one `status` suggests: something under "Added" raises the middle number, fixes only the last one. `python3 scripts/release.py prepare vX.Y.Z` dates both changelogs and commits `docs: release vX.Y.Z`.
6. **Package.** `python3 scripts/release.py build` packages both systems, signs, verifies the signature against the key in installed panels and starts the archive of this system.
7. **Ask once.** Pushing and publishing cannot be taken back: installed panels offer the update at once. Show the user the version, the commits that go up, the notes in short, the gate's result and what has not been tried on a real host. Then wait for a yes. "Release it" at the start is a request to prepare all this; it replaces the question only when the user said to publish without asking again.
8. **Publish.** `python3 scripts/release.py publish --yes vX.Y.Z` pushes main and the tag together, uploads to a draft, makes it public and compares a fresh download. If it stops, repair the cause and run the same command again; it continues.
9. **Report** in Chinese: the version with its link, what was checked, what is still open. Deploying to a host and updating the wiki are separate and each needs its own yes.

## When it stops

| Message | Do |
|---|---|
| No signing key is set | Ask the user where the key is, then `git config owohost.signKeyFile <path>` (kept in this checkout only). Never print, copy or commit the key, and never release unsigned. |
| GitHub has commits this checkout lacks | `git pull --rebase`, look at what came in, then run the gate and `build` again |
| The archives were not built from HEAD | `build` again |
| The tag exists and points to another commit | Do not move a published tag: panels may have that version. Release the next number |
| Published, but broken | Tell the user. Fix it and release the next patch version. Withdrawing the release needs their yes |

## Changing the script

Its decisions are tested in `scripts/release_test.py`, which the gate runs. Try a changed `publish` in a clone whose `origin` leads to a bare local repository, with a stand-in `gh` first in `PATH` and a throwaway signing key, never against the real repository.
