# Collector release procedure

## Candidate acceptance

Use the successful **push to main** run of Collector CI for the approved
source commit. A pull request check does not qualify. Follow the
`shiftsec/ci` details link and record the full commit SHA, workflow run URL
and attempt. Check all four distribution Acceptance lines for Ubuntu 24.04
LTS and Debian 12 on amd64 and arm64. For each architecture the package
checksum must agree across both distributions and with the retained files.

Download the original Actions ZIP for `candidate-<source SHA>-<attempt>`.
Record its numeric artifact ID and run `sha256sum` on the ZIP before
extracting it. Compare with Digest in the **Verify retained candidate**
Acceptance line. In the extracted directory run

```sh
sha256sum candidate.json
sha256sum --check --strict SHA256SUMS
jq -r '.sha256 | to_entries[] | "\(.value)  \(.key)"' candidate.json | sha256sum --check --strict
```

Check Metadata against the first result. Verify the collector and contract
versions, source SHA and exact file list in candidate.json. Compare CHANGELOG.md,
FIELD_GUIDE.md, packaging/README.md, both schemas and all three examples
byte-for-byte with the approved commit. Record the full declaration JSON,
both package filenames and SHA-256 values, and the checks above in the QA
report. Confirm the publication and public download jobs were skipped.

## Requesting v0.1.0 in E6.1.6

Only after acceptance, add **one file** at `releases/0.1.0.json` in a
release-only PR. Copy the JSON from the accepted run's log and compare
every field against the QA report. The format below uses illustrative IDs
and placeholders. Both digests are lowercase SHA-256 hex without a prefix.

```json
{
  "Version": "0.1.0",
  "Source": "<40 lowercase hex digits>",
  "Run": 123,
  "Attempt": 1,
  "Artifact": 456,
  "Digest": "<64 hex digits for the original ZIP>",
  "Metadata": "<64 hex digits for candidate.json>"
}
```

Merge the reviewed PR into main by itself. Only a non-forced main push
adding that file alone requests publication. Do not edit or remove it later.
The normal build still runs, but publication reads only the declared
artifact from the successful main run. If it expires or the run identity
changes, stop and obtain fresh QA acceptance. Never substitute a rebuild.

The job creates a lightweight tag at Source and stages the verified files
in a draft. Release assets use the original basenames except that
packaging/README.md becomes INSTALL.md. The JSON files keep their exact
bytes. The release description links to the versioned assets. A rerun
checks an existing public release without changing it. Investigate a
conflicting tag, incomplete draft or mismatched release manually. The job
never moves a tag or replaces an asset.

For final acceptance record the release URL, tag, resolved source SHA,
both package checksums and the successful anonymous download Acceptance
line from the separate public job. Confirm shiftsec/ci succeeded on the
declaration merge commit.
