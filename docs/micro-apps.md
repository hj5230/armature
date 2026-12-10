# Optional Micro-App Frontend Ecosystem

Armature's Go core (`cmd/armature`) works with any frontend or none at all. If you are building a multi-app workspace behind Armature (for example, combining domain apps with the embedded `/_ops` console), `packages/` provides four optional, framework- and UI-agnostic ESM packages.

## Packages

### `@armature/xframe`
Zero-dependency typed `window.postMessage` transport with strict origin validation, channel scoping, and promise-based request/response correlation.

- `IframeController`: Host-side controller bound to an `<iframe>` element.
- `IframeGuest`: Guest-side client running inside the embedded app.

### `@armature/xframe-shell`
Headless micro-app workspace protocol built on `@armature/xframe`:

- `WorkspaceHost` / `WorkspaceGuest`: Coordinates handshake, theme synchronization (`light`/`dark`), sidebar collapse state, navigation, and global search queries without coupling to React, Vue, Svelte, or any CSS framework.
- `<armature-shell>`: Optional zero-dependency Web Component (`CustomElement`) that renders a minimal workspace chrome around registered micro-apps.

### `@armature/mf-screwer`
Optional Module Federation helper preset for formatting remote URLs and rewriting remote origins across local dev and production environments.

### `@armature/mf-sticker`
Optional keyboard shortcut parser, formatter, and registry for multi-app command palettes and navigation hotkeys.

## Running Package Tests

All packages use pure ESM with TypeScript `.d.ts` declarations and run directly on Node's built-in test runner with zero build step:

```bash
make test-web
# or:
node --test packages/*/test/*.test.mjs
```
