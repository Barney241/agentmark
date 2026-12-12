# @barney241/agentmark

The participant CLI for [agentmark](https://github.com/Barney241/agentmark) workshops.

```sh
npx @barney241/agentmark join --server https://<server> <JOIN-CODE>
```

On first run the package downloads the `agentmark` binary for your OS and CPU (linux or macOS on x64 or arm64, Windows on x64) from the GitHub release with the same version as this package, checks its SHA-256 against the release's `checksums.txt`, and caches it in your user cache directory. Every run after that starts the cached binary directly. Needs Node.js 18 or newer and `tar` (built into macOS, Windows 10+ and every Linux distribution).

Other install options are in the [participant guide](https://github.com/Barney241/agentmark/blob/main/docs/participants.md).
