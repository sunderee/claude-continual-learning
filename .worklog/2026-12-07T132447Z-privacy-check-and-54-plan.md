# The privacy check, and a plan for #54

## Their words

No new message since the last entry.

## What I did

- The eval suite ran again with the fixed graders. With the plugin, all 24 runs passed again. Without it the score was 0.19, because one of three runs of `recall-a-decision` passed. The mean gain was +0.81. I put these figures in the README and the pull request, committed, and pushed #94. Its CI is running.
- For #52, I read the work log and the whole git history for anything private.
  - The work log names no paths, emails or client code. `./check` agrees: "holds nothing private".
  - The history holds no home-folder paths except test data such as `/home/sam`, and nothing that looks like a token.
  - Three things remain for the owner. Their name and email are the author of 208 commits, and that becomes public with the repository; history is left as it is. The old challenge brief in the history links the organisers' Slack. And #70's steps before going public: delete the `MACOS_RUNNER` variable, remove the runner, and delete the logs of every run whose macOS job ran on this Mac, since they name the machine and show home-folder paths.
- I read the M9 issues and the code #54 would build on, and wrote down a design for it.
  - Deliveries are counted already, through all three hook routes.
  - `recall` does not count, and in the trial Claude often recalled a lesson before a hook could give it. So `recall` must count as a use too, or the audit would propose retiring lessons that are in use.

## Files changed

This entry only.

## Where it stands

Not finished: waiting for CI on #94, then the merge, then #54.
