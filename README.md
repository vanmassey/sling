# sling

[![Tests](https://github.com/vanmassey/sling/actions/workflows/ci.yml/badge.svg)](https://github.com/vanmassey/sling/actions/workflows/ci.yml)

A small, zero-configuration way to move files over local Wi-Fi and short notes across an air gap.

## Quick start

Install Go 1.22 or newer, then build and run Sling:

```sh
go test ./...
go build -o sling .
./sling
```

On a desktop, double-click the built binary to open the local dashboard. Sling prints a session link and code. Open that link on the other device; select files or a folder to upload, then download the shared ZIP from either device.

The browser interface is embedded in the binary. The receiving browser needs no app or terminal.

## Examples

```sh
# Start a temporary local session
./sling

# On the receiving device, open the printed http://<computer-lan-ip>:<port> address,
# choose files, then download sling-transfer.zip.
```

Sling streams uploads to temporary files and builds a ZIP with Store entries when downloaded, avoiding compression CPU cost and whole-file memory buffering. Offline mode splits short notes, links, or tiny files into looping QR frames on screen and reassembles them from a camera scan. The static offline page is published with GitHub Pages.

## Limits and security

- LAN transfers work only when devices can reach each other on the same local network. Guest Wi-Fi isolation and firewall rules can block this.
- Each session accepts at most 100 MiB in total and 100 files. Uploads beyond either limit are rejected.
- Session links use a cryptographically random 128-bit code. Treat the link as a temporary bearer credential and share it only with intended devices.
- LAN transfer uses unencrypted HTTP. Anyone able to observe traffic on the local network may be able to read transferred files and the session code. Use a trusted network; Sling does not provide transport encryption.
- Files are temporary and removed when Sling exits. The ZIP is uncompressed, so it is roughly the sum of the original file sizes.
- Choose files or a folder in the browser. Folder paths are retained in the downloaded ZIP.
- Offline QR mode supports text up to 1,200 UTF-8 bytes or a file up to 512 bytes. Both devices need the offline page loaded or downloaded before they disconnect. The receiving browser must support BarcodeDetector and allow camera access; camera access generally requires HTTPS or localhost. Animated frames are best viewed with the screens steady and well lit.
- Sling does not provide internet relay, accounts, resumable transfers, or background service.

## Static offline page

The `docs/` page is published at [vanmassey.github.io/sling](https://vanmassey.github.io/sling/). It needs no server for offline QR notes, links, and tiny files.

## Tests

```sh
go test ./...
go vet ./...
```

GitHub Actions runs the tests and vet on pushes and pull requests.

## Development

Sling uses only the Go standard library. The web UI is embedded with `go:embed`; there are no Go modules to download. Run `go test ./...` before sending changes.

## Future work

- Larger offline payloads with more efficient QR framing.
- A safer optional passphrase and resumable LAN transfers.
