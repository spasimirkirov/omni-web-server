# Contributing

Bug reports, ideas and pull requests are welcome, in English or Bulgarian.

- **Bugs:** open an [issue](https://github.com/spasimirkirov/omni-web-server/issues/new/choose).
  Security problems go through [SECURITY.md](SECURITY.md) instead.
- **Larger changes:** open an issue first, so that no work is wasted.

## Pull requests

1. Build it as described in the README under *Building from source*.
2. Set `OMNI_DEV=1` when you run your copy: it then leaves the hosts file, PATH
   and registry alone and can run next to the installed one.
3. Add a test for new behaviour and for every fixed bug.
4. Run what CI runs:

   ```sh
   gofmt -l .                 # prints nothing
   go vet ./... && go test ./...
   cd desktop && cargo check --locked
   ```

5. Add a line for the user under *Unreleased* in [CHANGELOG.md](CHANGELOG.md).

The server uses only Go's standard library; please keep it that way. Changes to
installing, starting or stopping are also covered by
`scripts/test-components.ps1`, which downloads everything into an empty folder.

By contributing you agree that your work is released under the [MIT License](LICENSE).
