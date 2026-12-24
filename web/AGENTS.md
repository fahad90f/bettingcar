# Working in web/

Read these before changing anything here:

- [CONVENTIONS.md](CONVENTIONS.md): the rules every page and component follows.
- [README.md](README.md): structure, scripts, the design system, how to add a page, a
  component or an API call.
- `../docs/ARCHITECTURE.md`: the system as a whole.

The design system is shown, in every state, at `/dev/styleguide` (`pnpm dev`, local only).
Before calling work done run `pnpm lint`, `pnpm typecheck`, `pnpm test` and `pnpm build`,
then check the page in a production build: the Content Security Policy only applies in
full there.

<!-- BEGIN:nextjs-agent-rules -->

## This is NOT the Next.js you know

This version has breaking changes — APIs, conventions, and file structure may all differ from your training data. Read the relevant guide in `node_modules/next/dist/docs/` (resolved from this file's directory; in monorepos the `next` package may not be visible from the repo root) before writing any code. Heed deprecation notices.

This block is written and re-added by `next dev` — verify at `node_modules/next/dist/server/lib/generate-agent-files.js`. Removing it from a diff only re-creates the uncommitted change; committing it with your work keeps the tree clean.

<!-- END:nextjs-agent-rules -->

<!-- BEGIN:nextjs-agent-upgrade -->

## Next.js upgrade reminders

Upgrade reminders emitted by this project's installed Next.js CLI during `next dev` or `next build` are part of the `experimental.agentUpgrade` workflow. Follow these reminders' instructions while respecting user instructions declining upgrades.

<!-- END:nextjs-agent-upgrade -->
