### Added

- PiG Roam: work in the same chats with other people. Whoever you invite to a project as a member sends to its agents, stops them and answers what they ask; a guest reads. Everybody sees messages and answers as they come, with the name of whoever wrote them. No other service is needed.
- PiG Roam: paste a picture into the message field to attach it.

### Fixed

- PiG Roam: **Share…** in the sidebar makes a working invite to the project. It failed for everybody with "needs managePeople tick". <!-- fix: 57271db3057f046e08614468a7bef7603964ea80 --> <!-- cause: the sidebar knows a project by its folder and the server by its id, and the Share window passed the one for the other --> <!-- tests: apps/pig-roam/internal/runtime/roamgui/coding/folders.test.mjs -->
- PiG Roam: an invite's link can be opened from another device. It named this computer only, and nothing said so. The window warns, takes the address others reach and remembers it. <!-- fix: a93b13330e6de0c4c147d408569a0eb1a44f0a7e, 942daa901ee79da2a8ee621354b49308c4a4d0db --> <!-- cause: the link was made from the address the owner's own page was open at, which is 127.0.0.1 unless told otherwise --> <!-- tests: TestResolveInviteURL, apps/pig-roam/internal/runtime/testdata/webhost/host.test.mjs -->
- PiG Roam: terminals are sharp on high-resolution screens. <!-- fix: f394b30055ece7c29d4516b082d18fa6db8e14d4, 4e6819d493106f50d6ee89b7f079588e4a7a982a --> <!-- cause: the terminal's canvas had one pixel for each CSS pixel, which such a screen stretches --> <!-- tests: apps/pig-roam/internal/runtime/roamgui/terminals_ui/terminal-view.model.test.mjs -->
- PiG Roam: an automatic backup that cannot be written is reported and tried again. It ended PiG Roam. <!-- fix: a39012c530704ea4f7d862ec986a29b91e9535a8 --> <!-- cause: the backup's scheduler was given no function to call for a failed upload --> <!-- tests: TestAFailedScheduledUploadIsReportedAndTriedAgain -->

### Upgrading

- PiG Roam: people you already invited as members can now send to the agents in the projects you shared with them. Those agents work on your computer as you, with your files and your providers. Take out whoever should not, or invite them again as a guest.
