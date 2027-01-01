### Fixed

- Node extension providers no longer wait for a socket drain after every small streamed event. A busy connection still pauses producers and wakes waiting extensions when it can accept more data. <!-- fix: d3594878eb -->
