# History

Portal's design documents from before Ledger, as Agentic Workflows left them on its `agentic-workflows-state` branch on 13 Dec 2026, copied word for word. They hold the talk, research and investigation behind the decisions, with every change of mind and dead end. They're frozen: the record check refuses any change to them.

The record is what holds now. Never rely on a history file without checking the record: a point here may since have been replaced or overtaken, and the record says what stands. Almost all of it was talked through while Portal ran on Zellij, then on tmux. In November 2026 Portal moved to zmx outside Workflows, and tmux was stripped from the code: the design it was built from is `specs/built/zmx-backend.md`. Each entry replayed from Workflows' event stream names in `said` and `cites` the headings here, or in `specs/built/`, it came from.

Workflows kept the work in units, one folder each. Each completed unit's spec is in `specs/built/<unit>.md`: a quick fix's is its summary, and v1's is the epic's spec. The rest of each unit is here:

- **`v1/`**: the epic Portal was first built from, as CX, then ZW on Zellij, then mux and Portal on tmux. Its seven topics each have their discussion in `topics/<topic>/log.md`. Its discovery session holds the research it started from, and `assets/specs/zw.md` is the Zellij-era spec.
- **`<unit>/topics/<unit>/log.md`**: every other unit's discussion, or for a bugfix its investigation.
- **`<unit>/discovery/session-001.md`**: the discovery session that shaped the unit.
- **`<unit>/seeds/`**: the inbox items a unit was started from.
- **`<unit>/assets/`**: what a unit drew on: research, design mockups and earlier analyses.
- **`<unit>/manifest.json`**: Workflows' state for the unit: its type, status, dates and phases.
- **`tui-redesign/`, `resume-survives-worktree-cwd-move/` and `split-oversized-go-files/`**: three units cancelled unbuilt. The last kept its spec, in `assets/specs/`.
- **`agent-first-portal/` and `tagging-and-filtering/`**: two epics still in talk when Workflows was taken out. Each topic's `brief.md` is what discovery handed it, `log.md` its discussion so far, and `mail/` the notes passed between topics. The agent-first epic's plan, `assets/portal-control-plane-plan.md`, is what 74 of its entries draw on.
- **`product/`**: the one product session Workflows held, on 6 Nov 2026, about what Portal could become, with the plan and two notes on prior art it read in `assets/`.
- **`inbox/bugs/` and `inbox/ideas/`**: what Workflows' inbox still held. Eight are open questions in the record now; the menu inside a session was settled since by the zmx design, and the session file says so.
- **`inbox/archived/`**: inbox items Workflows had already taken up into units.

The record was replayed from Workflows' event stream, `.ledger.jsonl` on the state branch: 3,146 decisions, 1,141 findings and 726 questions, each keeping its old id in `origin.was`. The stream's 82 asset events tie an entry to a file here: a decision or finding names the file in its evidence, and a question cites the file's title. Each entry is dated the day its topic's first file entered Portal's git history, as the stream dates every event the day Workflows' migration wrote it. Tick's tasks came across to `.tick/tasks.jsonl`. The knowledge records, which Workflows built from the stream, its roadmap and settings stay on the state branch.
