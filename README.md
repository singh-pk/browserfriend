# browserfriend

An MCP server that lets AI agents use a real Chrome the way a person does, in few tokens.

**Work in progress.** Not ready for use yet.

- **Its own Chrome, as a normal browser.** It starts your installed Chrome on a separate profile, without the flags automation tools add: no "controlled by automated test software" bar, `navigator.webdriver` false, no headless mode. It changes no fingerprint and patches nothing.
- **Leaves few traces in the page.** It never turns on the DevTools domains pages can detect (Runtime, Console, Log). Its scripts run in an isolated world the page cannot see, and clicks and keys arrive as trusted events at a person's pace.
- **Few tokens.** The agent sends a short JavaScript program that reads pages, filters in code and returns only what it needs. Actions that need a look in between go one per call.

Licensed under [Apache-2.0](LICENSE).
