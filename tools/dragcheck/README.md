# Native drag regression fixture

This window uses the production SFTP rows and terminal components with mock
backend methods. It never connects to SSH or reads/writes user profiles. Terminal
input is recorded on screen instead of executed. Both panes have broadcasting
enabled to catch accidental delivery to more than the explicit drop target.

Build from the repository root (use the same Go toolchain as `build.sh`):

```sh
(cd frontend && npx vite build --config tests/native-drag/vite.config.ts)
CGO_LDFLAGS='-framework UniformTypeIdentifiers' go build -tags desktop,production -o build/bin/dragcheck ./tools/dragcheck
./build/bin/dragcheck -ui "$PWD/build/bin/dragcheck-ui"
```

Alternatively run the Vite command from `frontend` directly:
`npx vite build --config tests/native-drag/vite.config.ts`.

Manual checks on macOS:

1. Drag `app.jar` onto the upper pane. Expect `same: "app.jar"`.
2. Drag it onto the lower pane. Expect `other: "/data/app/app.jar"`.
3. Repeat with `start.sh`, `中文 name.jar`, and `logs`. All types must work.
4. Check multiple rows and drag a checked row. Expect space-separated names
   (upper pane) or paths (lower pane).
5. No record may contain an appended Enter/interpreter or `ERROR: broadcast`.
6. Drag a disposable local file from Finder into the window. The native local
   file event counter must increase; terminal input must not increase and the
   page must not navigate. No upload actually takes place in this fixture.
7. Run with `-block-webview-drop` to reproduce the previous native configuration.
   It consumes the native operation instead of forwarding the DOM drop.

The visible DOM phases help distinguish a completed native drop from a mouse
automation attempt that only starts/cancels dragging. Unit tests or synthetic
DOM events do not establish that native WebKit dragging works.
