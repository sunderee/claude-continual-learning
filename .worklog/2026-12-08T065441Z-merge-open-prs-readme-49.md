**Their words:**

Great work! How about we merge the PRs that are currently open, and then look at #49 if there's anything more to do there.

**What I did:**

- I merged the two open pull requests once their checks passed: #107 (the demo's note on the simulated history) and #108 (GitHub's runners only, which closed #52).
- For #49, I compared the README's Guards section with the three corpus files the tests read. The README listed only some of what guards miss. I opened #109, which lists all of it and points to all three files.
- The code-review skill's reviewer found no bug and raised six points. A read of the README as a newcomer would meet it raised more. I fixed all six review points, and the newcomer points I could check:
  - a Remove section;
  - install scope, and that `--plugin-dir` needs a clone;
  - when the plugin's files first appear in a project;
  - what the first run needs;
  - the terms a newcomer meets undefined, and the id form;
  - both ways a rule gets blocked;
  - links to the spec's sections on GitHub.
- Before writing them I checked the facts:
  - In a throwaway config folder, I installed the plugin, ran one session and uninstalled it. The uninstall reported user scope and removed the plugin's data folder.
  - In the code, a failed shell command or a prompt that states a rule creates the state folder even with no ledger, so the README says that and not "nothing until the first learning".
- I brought two rows of the product spec's table in line with the code and the technical spec.
- `./check` had no FAIL; its two warnings are the two entries the owner chose to leave uncommitted. The tests that read the specs passed. CI passed all four checks, and I merged #109.
- I moved the local checkout to master and deleted the merged branch.

**Files changed:**

- README.md, docs/product-spec.md (PR #109, merged)
- this entry

**Where it stands:**

Done: no pull request is open. #49 stays open for its last box, someone else installing the plugin from the README alone, which needs a person. This entry is not committed yet: master takes no direct pushes, so it goes in with the next pull request.
