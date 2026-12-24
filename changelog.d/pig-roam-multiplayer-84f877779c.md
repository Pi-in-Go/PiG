### Added

- PiG Roam: work in the same chats with other people. Whoever you invite to a project as a member sends to its agents, stops them and answers what they ask; a guest reads. Everybody sees messages and answers as they come, with the name of whoever wrote them. No other service is needed.

### Fixed

- PiG Roam: **Share…** in the sidebar makes a working invite to the project. It failed for everybody with "needs managePeople tick". <!-- fix: 57271db3057f046e08614468a7bef7603964ea80 --> <!-- cause: the sidebar knows a project by its folder and the server by its id, and the Share window passed the one for the other --> <!-- tests: sharing names the project by its id at the server, also for one of its chats -->

### Upgrading

- PiG Roam: people you already invited as members can now send to the agents in the projects you shared with them. Those agents work on your computer as you, with your files and your providers. Take out whoever should not, or invite them again as a guest.
