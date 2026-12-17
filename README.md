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

A tag is `vMAJOR.MINOR.PATCH`, with no pre-release or build suffix. Flags come before the product and the tag.

## Signing Day

The release workflow opens the release as a draft. Once the whole workflow has finished, follow these steps in order. The example signs Umono v0.11.0; for the CLI, use `cli`, its tag and `umono-cms/cli`.

1. Check the draft and rebuild the tag:

   ```sh
   release-checker check umono v0.11.0
   ```

   Go on only if it ends with `can be signed`. If it ends with `cannot be signed`, the release is not signed: the differences are fixed and the release ships as the next patch.
2. Sign the `checksums.txt` that the tool wrote, with the release key and exactly the command it shows:

   ```sh
   minisign -S -m '/path/to/umono-v0.11.0/checksums.txt' -t 'release umono@v0.11.0'
   ```

   Add `-s` with the path of the release secret key if it is not minisign's default key.
3. Upload the signature to the draft:

   ```sh
   gh release upload v0.11.0 '/path/to/umono-v0.11.0/checksums.txt.minisig' -R umono-cms/umono
   ```
4. Check the whole draft, the signature included:

   ```sh
   release-checker verify umono v0.11.0
   ```
5. Run the publish workflow, first as a dry run, then for real:

   ```sh
   gh workflow run publish.yml -R umono-cms/umono -f tag=v0.11.0 -f dry_run=true
   gh workflow run publish.yml -R umono-cms/umono -f tag=v0.11.0
   ```

A mistake in the signature (the wrong key or the wrong comment) is fixed by signing again and replacing the file with `gh release upload --clobber`, then going on from step 4.

## `check`

```sh
release-checker check [-out DIR] PRODUCT TAG
```

`check` runs before signing, on the owner's machine. It downloads the draft with [gh](https://cli.github.com/), which must be logged in with access to the draft, and makes every check of `verify` except the signature: a signature already in the draft is neither required nor read. Then it rebuilds the tag itself and compares the build with the draft:

- **The build is a clean clone of the tag.** The Go is the `toolchain` of the tag's `go.mod`: the go command downloads it if it is not the local one. Each target is built the way the product's GoReleaser config builds it: `CGO_ENABLED=0`, `-trimpath`, the same `-ldflags` and the same main package. For Umono, `style.css` is generated first with Tailwind v4.1.18, whose binary is accepted only with its SHA-256. Tailwind runs on Linux and macOS, on `x86_64` and `arm64`.
- **The inside of each archive is compared, not its packing.** The list of files and each file's type, permissions and bytes must be the same as the build's. Timestamps, owners and gzip are not compared. Nothing is unpacked to disk: the archives are read as untrusted input, and a link, a device, a path that leaves the archive directory or a duplicate entry fails.
- For Umono, the `umono.json` uploaded to the draft is the one at the tag.

How the products are built is written in the tool, not read from the products. When a product's release config changes and the tool does not, the result is `cannot be signed`, never a wrong `can be signed`.

When every rule holds and the build matches, the result is `can be signed`. The tool writes the draft's `checksums.txt` to `DIR/checksums.txt` (by default `PRODUCT-TAG`, like `umono-v0.11.0`) and shows the commands of steps 2–4 above. Otherwise the result is `cannot be signed`: the tool shows the rules that fail or the files that differ, and writes no `checksums.txt`. When the draft breaks a rule, the tag is not built.

The tool refuses to start if `DIR/checksums.txt` already exists, so an older file is never mistaken for a new result. The exit status is 0 for `can be signed`, 1 for `cannot be signed` and 2 when the tool could not run: a wrong argument, an existing `checksums.txt`, or a failure of gh, git, the build or the download of Tailwind.

`check` needs `gh`, `git` and Go 1.21 or later on the `PATH`, and access to GitHub and to the Go module proxy.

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

## License

[MIT](LICENSE)
