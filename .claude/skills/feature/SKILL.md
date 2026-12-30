---
name: feature
description: Implement a pipi feature with the implementer agent, verify it with the checker agent, loop on findings, then open a merge request.
argument-hint: <feature request>
---

Feature request: $ARGUMENTS

You orchestrate; you do not write the feature code yourself.

0. **Base.** Record the current branch (`git branch --show-current`) as BASE. The checker diffs against it
   and the merge request targets it.

1. **Implement.** Start the `implementer` agent with `isolation: "worktree"`. Its prompt is the feature request
   verbatim, plus the spec section and files if the request names them, plus the line "Create your branch
   from BASE (`git switch -c feat/<name> BASE`)": the worktree itself starts from `main`, not from BASE.
   Keep its agent ID.

2. **Check.** Start the `checker` agent. Its prompt is the same feature request verbatim, plus BASE, the branch name
   and working-tree path from the implementer's reply. Do **not** pass the rest of the implementer's report:
   the checker must judge the branch, not the implementer's summary of it. Keep its agent ID.

3. **Loop, at most 2 rounds.** On `VERDICT: FAIL`:
   - `SendMessage` the checker's findings to the same implementer.
   - `SendMessage` the same checker: re-check the branch after the new commits.
   - If the implementer disputed a finding and the checker still fails it, stop and ask the user to decide.

   After 2 failed rounds, stop. Do not open a merge request. Show the user the open findings and say whether
   the implementer model is the likely limit (see `.claude/agents/implementer.md`, `model:`).

4. **Hand over on PASS.** If BASE has local commits that are not on `origin/BASE`, first rebase the feature
   branch onto `origin/BASE` (`git rebase --onto origin/BASE BASE <branch>` in its worktree) and re-run
   `go test ./...`, so the merge request carries only the feature. The remote is GitLab and `glab` is not authenticated, so push with merge request
   options from the repo:

       git push -u origin <branch> -o merge_request.create -o merge_request.target=<BASE> -o merge_request.title="<title>"

   Reply with the MR URL from the push output, one line on what it does, the checker's `Not verified:` list,
   and how many fix rounds it took.
