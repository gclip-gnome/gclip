# Contributing

Thanks for wanting to help! gclip is small on purpose, so the best patches are small too.

## Before you start

- For anything bigger than a bug fix, please open an issue first so we can talk it through.
- Bugs are easiest to fix when you tell us your GNOME version and what you copied
  (without the secret parts, please).

## Building

You need Go 1.24 or newer.

```sh
CGO_ENABLED=0 go build -o gclip .
./gclip
```

## Sending a patch

1. Fork the repo and make a branch.
2. Run `gofmt -l .` and `go vet ./...`. Both should print nothing.
3. Keep the commit message short and say *why*, not just *what*.
4. Open a pull request.

The GNOME Shell extension lives in `extension/`. After changing it, log out and back in
(or run a nested shell) to try it.
