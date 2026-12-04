# Probe and design proposal

**Their words:**

> Great questions! Let me provide you with answers to the best of my abilities:
> 1. Language. I asked in the Slack channel and received a response pointing us to the README: “README replaces this file: what your plugin does, how to install it, and what it writes where.” So, if we provide installation instructions, we can easily choose a different programming language than what we can reasonably assume every Linux/macOS machine comes with. I would choose Go for that task. Its standard library is great, testing requires no third-party dependencies whatsoever, and we can easily ship an executable binary.
> 2. Where the ledger lives: I absolutely think it has to be inside the project, human-readable and (preferably) committed. This is kinda what I see in Cursor’s Continual Learning plugin as well. I don’t want to introduce a private data folder or some dot folder in the user’s home root folder. I’m looking at this from a privacy and transparency perspective as well; people don’t like tools creatis on their filesystem, but an exposed file in the project root is probably the best way to go.
> 3. Who is “who”? Great question. I think this refers to the Git user. A project might have multiple people working on it (perhaps that’s an obvious statement), and if we’re committing decisions, we should commit who said what.
> 4. Capture friction: I don’t think we should have a configuration for every capture (yet); we should simply make it persistent. If this plugin is adopted by a larger community in the future, I don’t mind exploring that feature. For now, however, no.
> 5. Extra model calls. That’s fine, but we shouldn’t bother ourselves too much with pricing/token consumption/external model calls. If an extra model call has to be made, let it be made. We are perhaps a bit token/price-insensitive here, but I’d reckon the financials of using our plugin should come out cheaper than teaching the model everything from scratch every time work takes place.
> 6. Block threshold: that sounds reasonable; ions: I agree with your analysis.
> 8. Dev tooling. So the zero-dependency refers to the plugin code only, but not to development tools. With Go, for instance, we have fantastic development tooling that’s useful for plugin development, but not for plugin installation/running. GitHub Actions should be used to validate correctness, run tests, and produce plugin builds/releases.
> 9. Test projects. We will create a new project from scratch for testing later, not yet. Don’t worry about that one just now.
> 10. Time and working mode: do not worry about that; I’ll handle timing/work.
> 11. Usage budget: do not worry about that; I’ll handle budgeting.
>
> Regarding your request: approved; go for it.

**What I did:**

- I built three throwaway probe plugins and a tiny Go MCP server in my scratchpad, plus a scratch project in the system temp folder, and ran about a dozen short headless Claude sessions against them. Nothing went into `solution/`.
- From those runs I recorded real hook payloads and tested: context injection at five hook events, a hook denying a command in normal and bypass-permissions mode, a prompt-type hook from a plugin, a Stop hook asking Claude to continue, native path-scoped rules, and whether Claude records a remark made in passing through a plugin-provided tool.
- My first two runs were wrong: my hook list was malformed and Claude Code will not load `CLAUDE.md` from a scratchpad project. I fixed both and re-ran before using any result.
- I built a small Go binary for four platforms to measure size, start-up time and whether rebuilds are identical.
- A helper agent checked the Claude Code docs on how a plugin can ship a compiled binary. I searched the web for official Go tooling for AI agents.
- I deleted the temp project and two empty folders the probe runs had created under the Claude plugin data folder.
- I loaded their `human-prose` skill before writing documents. It says the substance of a document must come from them, so I wrote no spec documents yet and put my design proposal and the open decisions to them in the reply.
- I saved one note to my own memory folder (outside the repo) on how to run such probes, and updated another.

**Files changed:** none in the repo, apart from this entry.

**Where it stands:** waiting for them. I need their decisions on how the binary is shipped, the shape and name of the ledger, and a few smaller points before I write the product spec, technical spec and roadmap.
