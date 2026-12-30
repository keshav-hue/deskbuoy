# Contributing

Reports from other old phones and browsers are very welcome. Include the device, system version and browser.

Before sending a change:

```sh
swift build -c release --package-path host
node scripts/check.mjs           # server, login, viewing and control
(cd link && go vet ./... && go test ./...)
scripts/check-app.sh             # the packaged app; opens its window for a moment
```

For the Windows version, which mostly runs on a Mac too:

```sh
scripts/windows.sh               # copies the shared page and builds the app
(cd windows && go vet . ./win && go test . ./win && go build -o ../dist/check .)
node scripts/check.mjs dist/check
```

`scripts/check-windows.mjs` tries the real app on a Windows PC. It **does** move the mouse and type. GitHub runs it for
every change.

All others use a made-up screen, their own folder and their own ports. They never click or type on your Mac.

- Keep `host/Sources/Deskbuoy/web/` in ES5: no `let`, arrow functions, `?.` or template strings.
- Keep the Swift part free of outside dependencies.
- After changing `link/go.mod` or `windows/go.mod`, run `scripts/licenses.sh`.
- Hidden or silent modes will not be accepted.
