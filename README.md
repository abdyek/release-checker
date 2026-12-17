# release-checker

`release-checker` checks a release of [Umono](https://github.com/umono-cms/umono) or of its [CLI](https://github.com/umono-cms/cli) before it is signed and before it is published. It never signs: the owner signs `checksums.txt` by hand with [minisign](https://jedisct1.github.io/minisign/), on their own machine. The tool holds no secret key and no token, writes nothing to GitHub and publishes nothing.

```sh
go install github.com/umono-cms/release-checker@<version>
```

Use the version that the product's publish workflow pins, so the result on your machine and in CI comes from the same code. The tool's own releases are not signed: the Go checksum database guarantees the integrity of the module.

## Products

| Product | Repository | Archives | Signed comment |
| --- | --- | --- | --- |
| `umono` | `umono-cms/umono` | `umono_v0.11.0_Linux_x86_64.tar.gz`, `Linux_arm64`, `Darwin_x86_64`, `Darwin_arm64` | `release umono@v0.11.0` |
| `cli` | `umono-cms/cli` | `umono-cli_v0.6.0_linux_amd64.tar.gz`, `linux_arm64`, `darwin_amd64`, `darwin_arm64` | `release cli@v0.6.0` |

A tag is `vMAJOR.MINOR.PATCH`, with no pre-release or build suffix.

## `verify`

```sh
release-checker verify [-dir DIR] PRODUCT TAG
```

`verify` runs after the signature is uploaded to the draft. It checks the whole draft, the signature included, so a wrong key, a wrong comment or a missing file is seen before the publish workflow runs:

1. The release for the tag is an unpublished draft, and its name is the tag.
2. The draft holds exactly the files of the release: the four archives, `umono.json` for Umono, `checksums.txt` and `checksums.txt.minisig`. A missing or an extra file fails.
3. Every file is within its limit: the signature 4 KiB, `checksums.txt` 64 KiB, `umono.json` and the release information 1 MiB, an archive 100 MiB. A file over its limit is rejected, never cut. Each file matches the size and, when gh reports it, the SHA-256 digest of its asset.
4. `checksums.txt` has exactly one line for each archive and for `umono.json`, and every line matches its file.
5. The signature of `checksums.txt` verifies with the release key embedded in [`trust`](https://github.com/umono-cms/trust), and its trusted comment names this product and tag. Umono's update check and the CLI verify it the same way.
6. For Umono, the `version` of `umono.json` is the tag without its `v`.

Every file and the signature get a line of their own:

```
ok    release: draft v0.11.0
ok    umono_v0.11.0_Linux_x86_64.tar.gz: sha256 …
…
ok    checksums.txt: 5 lines
ok    checksums.txt.minisig: release umono@v0.11.0
ready: the draft of umono@v0.11.0 can be published
```

A line that fails starts with `FAIL` and names its problems. The exit status is 0 when the draft is ready, 1 when it is not and 2 when the tool could not run (a wrong argument, or gh failed).

### On the owner's machine

Without `-dir`, the tool downloads the draft with [gh](https://cli.github.com/), which must be logged in with access to the draft. Only the files of the release that are within their limits are downloaded, into a temporary directory that is removed at the end.

```sh
release-checker verify umono v0.11.0
```

### In the publish workflow

The `verify` job has no access to the draft and does not connect to GitHub. The `fetch` job downloads the draft, and `verify` reads it from a directory with `-dir`:

```
DIR/release.json   gh release view TAG --json tagName,name,isDraft,assets
DIR/assets/        gh release download TAG -D DIR/assets
```

```sh
mkdir -p draft/assets
gh release view "$TAG" --json tagName,name,isDraft,assets > draft/release.json
gh release download "$TAG" -D draft/assets
release-checker verify -dir draft umono "$TAG"
```

Flags come before the product and the tag.

## License

[MIT](LICENSE)
