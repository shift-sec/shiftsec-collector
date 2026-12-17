# ShiftSec Collector

ShiftSec Collector inventories Ubuntu and Debian hosts, running Docker
containers and the packages in their images. It sends a heartbeat at startup
and every 10 minutes. Inventory runs at startup, hourly and 30 seconds after
the last Docker container start or die event.

## Release 0.1.0

- Review the [field guide](FIELD_GUIDE.md) for transmitted values, exclusions,
  local image processing and how to interpret incomplete results.
- Read the [release notes](CHANGELOG.md) and
  [package build, installation and upgrade instructions](packaging/README.md).

Both messages use [contract 0.1.0](contract/0.1.0/README.md).

| Message | Schema | Examples |
| --- | --- | --- |
| Heartbeat | [Heartbeat schema](contract/0.1.0/heartbeat.schema.json) | [Heartbeat](contract/0.1.0/examples/heartbeat.json) |
| Inventory | [Snapshot schema](contract/0.1.0/inventory-snapshot.schema.json) | [Complete](contract/0.1.0/examples/inventory-complete.json), [partial](contract/0.1.0/examples/inventory-partial.json) |

## Configuration and access

Set `SHIFTSEC_API_URL` to the platform HTTPS base URL. Supply the server token
through `SHIFTSEC_TOKEN_FILE` or `SHIFTSEC_TOKEN`. The file takes precedence.
Delivery is outbound only. HTTP is limited to loopback tests.

Docker socket access **grants root-equivalent privileges** when the daemon
runs as root. The collector uses read operations on `/var/run/docker.sock`
by default. Set `SHIFTSEC_DOCKER_HOST` to an absolute socket path or a
`unix://` URL to select another socket.

For containerized collection, set `SHIFTSEC_HOST_ROOT` to the host filesystem
mount (default `/`). Use the host UTS namespace to report the host's hostname.
