**Their words:**

Regarding the spending limit: can we temporarily move to use entirely self-hosted GitHub runners? I'm sorry, but I'm not willing to spend money on GitHub on my personal account, and I'd much rather trust only the macOS variant. If and when this project takes off, we can think about raising the limit.

However, I believe what we should do is to simply turn the repository public. Are we ready for that? If yes, then I'll manually make it public. If not, and if some cleanups are still necessary, then let's perform them first before I mark the repository public.

**What I did:**

- I answered that a public repository settles CI: GitHub's standard runners cost nothing there. A self-hosted runner must not stay on a public repository, because anyone's pull request could run code on it. So I did not move CI to self-hosted only.
- I checked what becomes visible when the repository goes public:
  - the git history of every branch;
  - the names of all files ever committed;
  - every issue and pull request body, comment and review;
  - the release, the artifacts and the annotations;
  - the repository's secrets, variables, webhooks, deploy keys and environments.
- I found no real secrets and no real home-folder paths. Every hit was test data, or a pattern from which the secret check's tests build fake tokens.
- One log of a job that ran on the Mac held the home-folder path 33 times and the machine name. A hosted Ubuntu log held none.
- I did the cleanups #70 lists:
  - I deleted the `MACOS_RUNNER` variable.
  - I stopped the runner on the Mac. It ignored SIGINT, so I used SIGTERM, with no job running.
  - I unregistered it with `config.sh remove`.
  - I deleted the logs of the 88 runs it took. A deleted log now returns 404.
  - The runner's folder (4.6 GB) is still on the Mac.
- The macOS jobs of #102 and #104 had passed before that.
- I commented on #70 and updated my note about the runner.
- Two things are for the owner to accept before the switch, because only rewriting history could change them, and the rules forbid that:
  - About 237 commits carry the owner's name and personal email address.
  - The history holds the organisers' starter README, which links their internal Slack channel.

**Files changed:**

- none in the repository (GitHub settings, run logs and the runner on the Mac changed; issue #70 has a comment)

**Where it stands:**

Waiting for the owner. If they accept the two points above, the repository is ready for them to make public. Then I re-run CI on #102, #103 and #104 and continue the release.
