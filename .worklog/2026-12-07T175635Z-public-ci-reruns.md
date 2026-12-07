**Their words:**

I made it public, go ahead with the release. Regarding my email: this is not an issue at all, it's a part of being online, and besides, everyone can read my email from commit messages on other repositories. It's not a secret, and I don't pretend like it is.

**What I did:**

- I confirmed the repository is public.
- I re-ran the full CI of #103 and #104 on GitHub's runners, which cost nothing now. #102 gets a fresh run once master, with those two merged, comes into it.
- I saved the owner's answer about their email as a note for later sessions. Their email as commit author is fine to publish. Email addresses still stay out of the content I write.
- I updated my notes on the GitHub logins and the runner to say the repository is public.
- Secret scanning is off for the repository. It's free for public repositories, and turning it on is a setting for the owner.

**Files changed:**

- none in the repository

**Where it stands:**

Not finished. I'm waiting for CI on #103 and #104. Then I'll merge them, bring master into the release branch, merge #102, tag v1.0.0 and check the published files.
