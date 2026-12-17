# What ShiftSec Collector 0.1.0 sends

The collector sends two JSON messages under contract 0.1.0. Use the examples
to inspect the format. They illustrate values the schemas allow, including
optional fields that this build may omit.

| Message | Contract | Example payloads |
| --- | --- | --- |
| Heartbeat | [Schema](contract/0.1.0/heartbeat.schema.json) | [Heartbeat](contract/0.1.0/examples/heartbeat.json) |
| Inventory snapshot | [Schema](contract/0.1.0/inventory-snapshot.schema.json) | [Complete](contract/0.1.0/examples/inventory-complete.json), [partial](contract/0.1.0/examples/inventory-partial.json) |

## Access and data boundaries

The collector reads local host files and uses the Docker Engine socket to
watch events, list and inspect running containers, inspect images and export
them for scanning. **Access to a rootful Docker daemon grants root-equivalent
host privileges**, even though these operations only read data.

For each distinct image ID, the collector writes a temporary local Docker
archive, runs embedded Syft against it and requests deletion of the archive
when processing returns. It caches successes and failures by image ID for
the life of the process. The default scan timeout is 300 seconds.
`SHIFTSEC_SBOM_TIMEOUT` overrides it in positive whole seconds.

Messages exclude environment variables, secret stores, application
and database contents, logs, source code, user files, image layers, archives
and the full Syft document. Only the metadata below goes into JSON. Treat
names, references, allowed label values, package URLs and error details as
visible to the recipient. They can contain sensitive text, including secrets
embedded in metadata. The server token goes in the Authorization header.

## Delivery and timing

The collector validates each body locally and makes outbound HTTPS POST
requests under `SHIFTSEC_API_URL` with JSON and bearer authentication.
It opens no inbound listener. HTTP is restricted to loopback tests.
The contract limits heartbeats to 64 KiB and snapshots to 16 MiB.
The sender rejects oversized snapshots locally.

HTTP 202 means accepted. Network errors, HTTP 429 and 5xx cause retries of
the same body with delays doubling from 30 seconds to a maximum of 10 minutes
until acceptance, a terminal response or cancellation. Other responses end
the attempt. Redirects are disabled. Heartbeat ticks can coalesce during
retries. Each inventory trigger runs independently, so snapshots may arrive
out of collection order.

## Reading the fields

Fields are required unless marked optional. Only `last_snapshot_id` permits
JSON null. Empty lists travel as arrays. Objects reject unknown keys.
Scalar values are strings except for numeric ports and the nullable ID.

Both messages include `schema_version` (always `0.1.0`) and a `collector` object.

| Collector field | Value |
| --- | --- |
| `version` | Build version, `0.1.0` for this release. The schema accepts three numeric components with an optional hyphen suffix. The development default is `0.1.0-dev`. |
| `os` | Runtime OS, `linux`. |
| `arch` | Runtime architecture, `amd64` or `arm64`. |

### Heartbeat

At startup and every 10 minutes, the collector posts to
`/api/collector/heartbeat`. In addition to the shared fields it sends

- `sent_at` — UTC RFC 3339 time when the heartbeat was prepared.
- `last_snapshot_id` — optional in the schema. This build always includes
  it, initially `null` until a snapshot succeeds in this process, then the
  lowercase UUID of the most recently accepted snapshot, including partial
  snapshots. Restarting clears the value.

### Inventory snapshot

Each POST to `/api/collector/inventory` includes the shared fields and

- `snapshot_id` — a fresh lowercase UUID retained across retries.
- `collected_at` — UTC RFC 3339 time at the start of collection.
- `trigger` — `startup` at launch, `scheduled` every hour or
  `containers_changed` after 30 seconds without another Docker container
  `start` or `die` event following a change.
- `host` and `completeness` objects, plus `containers` and `images` arrays
  of up to 500 records each, described below.

### Host

Paths are relative to `SHIFTSEC_HOST_ROOT` (default `/`).

| Host field | Source and behavior |
| --- | --- |
| `hostname` | Current UTS namespace, 1–253 characters. An unusable name becomes `unknown` with a host issue. |
| `os` | Object from `etc/os-release`. Its three optional fields `id`, `version_id` and `pretty_name` come from `ID`, `VERSION_ID` and `PRETTY_NAME` respectively. Each is 1–512 characters when supplied. The object can be empty. |
| `kernel_release` | Optional, up to 256 characters from `proc/sys/kernel/osrelease`. |
| `architecture` | Optional, up to 32 characters. This build omits it. |
| `packages` | Package array from `var/lib/dpkg/status`, restricted to `install ok installed` records. |

### Running containers

Each container has a full `id` (64 lowercase hexadecimal digits), `name`
(with Docker's leading slash removed), configured `image_ref`, `image_id`
matching the image record and Docker's RFC 3339 `started_at` timestamp.
Names and image references must be 1–512 characters. Containers that
disappear before inspection or stop running are skipped.

The required `labels` object may be empty. Only these keys are copied,
each with a string value of at most 512 characters. Longer values are skipped.

- `org.opencontainers.image.source`
- `org.opencontainers.image.revision`
- `org.opencontainers.image.version`
- `com.docker.compose.project`
- `com.docker.compose.service`

`networks` lists up to 64 sorted network names (1–512 characters each).
`ports` lists up to 256 published bindings. Each has integer `container_port`
and `protocol` (`tcp`, `udp` or `sctp`). The schema makes `host_port` and
`host_ip` optional. This build requires a valid integer host port to emit a
binding and includes the host IP when nonempty (schema maximum 45 characters).
Both port numbers range from 1 to 65535. Unpublished ports are skipped.

### Images and software bills of materials (SBOMs)

Each distinct image referenced by retained containers has these fields.

- `id` — `sha256:` followed by 64 lowercase hexadecimal digits.
- `repo_tags` and `repo_digests` — arrays of repository tags and digests,
  each limited to 64 strings of 1–512 characters.
- `sbom` — object with `status` of `complete` or `failed`. The optional
  `tool` (up to 64 characters) is `syft 1.33.0` for both outcomes.
- `packages` — package array. A failed scan requires an empty array and
  the collector records an image issue. A successful scan can also find
  zero packages.

### Package records

The limit is 20,000 packages per host or per image. Each record contains

| Field | Host | Image |
| --- | --- | --- |
| `name`, `version` | dpkg package name and version, each 1–512 characters | Syft name and version with the same limits. The PHP interpreter cataloger's `php-cli` binary is reported as `php`. |
| `type` | `deb` | `deb`, `apk`, `rpm`, `binary`, `php-composer`, `npm`, `python`, `go-module`, `java-archive` or `other` for remaining types |
| `architecture` (optional, 32 characters maximum) | Always supplied from dpkg | When available from dpkg, APK or RPM metadata |
| `purl` (optional package URL, 1024 characters maximum) | Generated Debian package URL with architecture and available distribution metadata | Syft package URL when available, or a generic package URL for the renamed PHP binary |

Empty or oversized optional image package fields are omitted.

### Completeness and issues

`completeness.status` is `complete` when `completeness.issues` is empty.
This means collection reported no issues. Optional values can still be
absent. A `partial` snapshot contains 1–1000 issues and retains available
data. Check issues before interpreting an empty list as absence of software.

Every issue has `scope` and `reason`. Optional `subject` identifies the
affected item (up to 512 characters). Optional `detail` provides diagnostic
text (up to 500 characters). The collector uses these combinations.

| Scope | Reasons and effect |
| --- | --- |
| `host_os`, `host_packages` | `not_found`, `permission_denied` or `parse_error` for missing, inaccessible, invalid or otherwise unreadable host data. A failed dpkg read or parse leaves the host package list empty. Neither optional issue field is supplied. |
| `containers` | `docker_unavailable` clears both Docker lists on inventory request failure. `unsupported` includes detail about truncated lists or omitted invalid names, image references, networks, tags or digests. |
| `image_packages` | `timeout` for deadline expiry, `unsupported` for an invalid image ID or `internal_error` for other export or catalog failures, including package count or required text violations. The subject is the image ID and detail comes from the error. |

A partial snapshot must still pass validation. For example, an invalid image
ID retained in an image record prevents delivery of the entire snapshot.
