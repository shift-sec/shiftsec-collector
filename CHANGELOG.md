# ShiftSec Collector 0.1.0

The first release supports contract **0.1.0** on Linux amd64 and arm64.
The Debian package build produces a package for each architecture and
SHA-256 checksums. Both messages report the version supplied at build time.

- Startup and periodic heartbeats report the last accepted snapshot ID.
- Startup, hourly and Docker event snapshots report host and dpkg inventory,
  running containers, their published ports and networks, and distinct images.
- Embedded Syft catalogs image packages locally. Partial snapshots identify
  collection failures and retain available inventory.
- The collector validates JSON before outbound delivery and retries transient
  failures with the original payload.

See the [field guide](FIELD_GUIDE.md) for the transmitted fields, schema
limits and example messages.
