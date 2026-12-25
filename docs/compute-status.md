# Aggregate compute status in Shaky

The optional `/compute status` command reads only `GET /v1/metrics` with a
separate reader credential. It returns aggregate worker/job/tile counts and a
coordinator observation time through the bot's existing private response path.
It is disabled by default and contains no enrollment, worker identity, job
lookup, cancellation, revocation or participant-account linking commands.

Before a live guild trial, obtain approval for the compute source and workload,
participant consent and withdrawal, audience and guild visibility. Coordinate
with [discord#11](https://github.com/scoifa/discord/issues/11) and the
[compute rehearsal](https://github.com/scoifa/compute/blob/main/docs/shaky-status.md).
The implementation has mock/TLS fixture validation; live guild registration,
visibility and permissions remain unverified. Do not deploy or register it as
part of a code review.

For an authorized trial, supply the same feature options to both explicit command
registration and runtime startup:

```sh
scoifa-bot --guild "$guild" --compute-url "$origin" \
  --compute-token-file "$reader_file" --compute-ca "$ca_file" --register-commands
scoifa-bot --guild "$guild" --database "$database" --compute-url "$origin" \
  --compute-token-file "$reader_file" --compute-ca "$ca_file"
```

Bot credentials still use the existing runtime secret mechanism. Keep the
compute reader token separate, private, outside Git and the Nix store. Omit
`--compute-ca` for system-trusted HTTPS; never disable hostname verification.
The CLI options are available for standalone launch; this change does not extend
the NixOS module's configuration interface.

A three-second deadline bounds the verified HTTPS request. Redirects are not
followed, response bodies are bounded to 4 KiB, and the payload must contain
only the five documented fields with valid nonnegative counts and a timestamp.
Observations more than 30 seconds old or more than five seconds in the future
are unavailable. Keep host clocks synchronized. Counts reflect an observation,
not an uptime guarantee or individual contribution.

HTTP errors, missing/revoked credentials, TLS/transport failures, timeouts,
invalid payloads and stale observations all produce `Compute status unavailable.
Try again later.` No raw errors, tokens, IDs, previous healthy result or zero
fallback are displayed. A healthy source with actual zero counts remains valid.

To rotate, provision a replacement reader privately, restart the bot with its
file, confirm aggregate reads, then revoke the old principal. Revoke first on
suspected exposure. To withdraw, disable the source, restart, revoke the reader,
and remove the guild command through an approved Discord operation. Existing
registration upserts commands and does not delete stale guild commands.
