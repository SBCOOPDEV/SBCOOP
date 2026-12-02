# Releasing a version

A release is a normal GitHub release (not a pre-release) that holds five files:

| File | What it is |
|---|---|
| `sbcoop-launcher.exe` | the launcher |
| `sb-coop-mod-<version>.zip` | the mod, with `SBCOOP/` as the root folder |
| `UE4SS_v4.0.0.zip` | UE4SS 4.0.0, unchanged (MIT license, its `LICENSE` file is inside) |
| `manifest.json` | list of the files: version, address, size, SHA-256 |
| `manifest.json.sig` | ed25519 signature of `manifest.json` |

The launcher only reads the manifest of the **latest normal release**, so the
file names in the release must be exactly the ones written in the manifest.

## Once: the key pair

```
sbcoop-release keygen -dir <a folder outside the repository>
```

It writes a private key and a public key. The private key stays on the
developer's PC, never in the repository, never shared. The public key goes into
`launcher/update_key.pub`; a launcher built with it accepts only manifests
signed by that private key. The tool refuses to overwrite an existing key.

## Each version

1. Set the version numbers:
   - `launcher/paths.go`: `launcherVersion`
   - `mod/SBCOOP/Scripts/main.lua`: `MOD_VERSION`
   - `launcher/notes.go`: `builtinNotesVersion`, and write the notes in
     `launcher/notes_builtin.md` (shown when GitHub cannot be reached).
2. Run every test (see [BUILDING.md](BUILDING.md)).
3. Build `sbcoop-launcher.exe` and `sbcoop-release.exe`.
4. Zip the mod with its folder as the root:
   - Linux: `cd mod && zip -r ../sb-coop-mod-0.0.1.zip SBCOOP`
   - Windows (PowerShell): `Compress-Archive -Path mod\SBCOOP -DestinationPath sb-coop-mod-0.0.1.zip`
5. Write the manifest (the mod version is read from the zip):

   ```
   sbcoop-release manifest -tag v0.0.1 -launcher sbcoop-launcher.exe -launcher-version 0.0.1 -mod sb-coop-mod-0.0.1.zip -ue4ss UE4SS_v4.0.0.zip -ue4ss-version 4.0.0 -notes launcher/notes_builtin.md
   ```

   Add `-min-launcher <version>` when the new mod needs a recent launcher.
6. Sign it, on the developer's PC:

   ```
   sbcoop-release sign -key <private key file> manifest.json
   sbcoop-release verify -pub <public key file> manifest.json
   ```

7. On GitHub: Releases, Draft a new release.
   - Tag: `v0.0.1` (the same as `-tag`), target `main`.
   - Title: `SB COOP 0.0.1`. Notes: the same text as `notes_builtin.md`.
   - Attach the five files.
   - Leave "Set as a pre-release" unticked, then Publish.
8. Update the README (versions and progress).

Changing a file after signing breaks the signature: make the manifest again,
sign it again and upload both files again.

## Beta versions

1. Publish the beta as a pre-release with its own tag (for example
   `v0.0.2-beta.1`) and its files.
2. Add it to the manifest of the latest normal release:

   ```
   sbcoop-release manifest -tag v0.0.2-beta.1 -channel beta -mod sb-coop-mod-0.0.2-beta.1.zip -out manifest.json
   ```

   Run it on the `manifest.json` of the latest normal release: the stable
   channel is kept.
3. Sign again and replace `manifest.json` and `manifest.json.sig` in the
   latest normal release.

Players who chose the beta channel in Settings then see it; the others stay on
stable.
