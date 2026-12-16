# Debian packages for ShiftSec Collector

## Build

From the repository root with Go 1.24.1 or later and the modules from
`go.mod` and `go.sum` available, build the first candidate with one command.

```sh
go run ./packaging 0.1.0 dist
```

Use a numeric major.minor.patch version without a leading `v` or leading
zeroes in multi-digit components. Use a fresh output directory per release.
The command cross-compiles with CGO disabled and writes three files.

- `dist/shiftsec-collector_0.1.0_amd64.deb`
- `dist/shiftsec-collector_0.1.0_arm64.deb`
- `dist/SHA256SUMS`

The version appears in both outgoing messages. The contract stays at 0.1.0.
With dependencies cached, `go test ./...` builds both packages in a temporary
directory and verifies their contents and checksums offline.

## Verify and install

On Ubuntu 24.04 LTS or Debian 12, put the package for your architecture
(`dpkg --print-architecture`) and the matching trusted `SHA256SUMS` in the
same directory. From that directory verify the selected file. Continue only
if the command reports OK for that filename.

```sh
version=0.1.0
package="shiftsec-collector_${version}_$(dpkg --print-architecture).deb"
awk -v file="$package" '$2 == file' SHA256SUMS | sha256sum --check -
```

Install with one command in the same shell.

```sh
sudo apt install "./$package"
```

The package installs only `/usr/bin/shiftsec-collector`. Syft is linked into
the executable. No separate Syft program, credentials, service or automatic
updater is installed.

## Configure and start

Run on the host with Docker running. The collector reads host package data
and uses the Docker API through `/var/run/docker.sock` by default. Access to
a rootful Docker socket can grant root-equivalent control of the host,
including to members of the docker group. Use a trusted account with the
required access. Never make the socket world-writable.

As that account, save the issued token alone in a private file such as
`$HOME/.shiftsec-token` with mode 0600. Set the HTTPS API base URL to your
deployment and start the collector in the foreground.

```sh
export SHIFTSEC_API_URL=https://api.example.com
export SHIFTSEC_TOKEN_FILE="$HOME/.shiftsec-token"
/usr/bin/shiftsec-collector
```

The collector sends a heartbeat and inventory at startup. Stop it with
Ctrl+C or SIGTERM.

## Manual upgrade and removal

For an upgrade, stop the running process, obtain the newer package and
matching checksum file, and repeat verification with `version` set to the
new release. Run the same `sudo apt install "./$package"` command and restart
with the same configuration.

To uninstall, stop the process and run `sudo apt remove shiftsec-collector`.
Revoke the token and remove its file separately when no longer needed.
