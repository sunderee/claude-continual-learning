# The shared download, built

## Their words

> Go ahead with the planned order, let's work as fast as possible. I agree with the plan as to when to release the repository to the public. I would not rename the branch name from master to main, sorry, but it's a convention that I hold myself. You are free to tag and publish a release once the checklists passes.
>
> Regarding my free tim on Tuesday: the second all the work is done, I'll be right here, ready to get things done. If it's faster than Tuesday, even better :)

## What I did

- I noted their answers in my memory of their decisions: the plan's order, going public after my check, keeping `master`, and that I may tag and publish the release.
- For #89, I wrote the tests first: launchers that start together make one request, share a failure, take over from a killed launcher, wait at most 30 seconds for a live one, go on alone without `sleep`, leave a lock they cannot remove, and remove a lock over a minute old. All failed against the old launcher.
- I made the launcher share one download through a lock folder in the cache that holds the process id. One test found two bugs on the way, which I fixed: a lock it could not remove made it wait 30 seconds, and `rm` printed an error.
- I broke the launcher on purpose in 14 ways, one at a time. The tests caught all 14.
- I ran one real session, logged out, against a local stand-in for the releases that sends about 460 KB/s. The two launchers made one request between them, the download took 9.5 seconds, and the tool server connected after 10.4 with its 5 tools.
- I fixed three linter findings in the new tests, and wrote the design into the technical spec.

## Files changed

- `solution/bin/continual-learning`
- `solution/launcher_test.go`
- `docs/technical-spec.md`
- `.worklog/` (this entry and the two before it)

## Where it stands

Not finished: the pull request for #89 is next, then its review and CI.
