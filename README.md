# SCOIFA Discord

Two Go tools for student-run Discord communities.

| Application | Executable | Who uses it |
| --- | --- | --- |
| Shaky Bot | `scoifa-bot` | Members and event organizers. A persistent service handles slash commands and opt-in reminders. |
| Whacky Bot | `guildctl` | Guild operators. A short-lived CLI reviews and applies a declared server layout. |

- [Member and organizer command guide](docs/community.md)
- [Application architecture](docs/architecture.md)
- [Guild schema, adoption and recovery](docs/provisioning.md)
- [Operator deployment, updates and rollback](docs/deployment.md)
- [Optional aggregate compute status](docs/compute-status.md)
- [Reusable student community layout](examples/student-community.yaml) and [starter messages](examples/starter-messages.md)
- [Contributor checks](CONTRIBUTING.md)

The first SCOIFA deployment previously ran Shaky on a Raspberry Pi 4 and registered slash commands. A reviewed Whacky apply previously ended with an empty diff. See the [operator runbook](docs/deployment.md) for the recorded evidence and current verification procedure.

## Offline version information

Run `scoifa-bot version` or `guildctl version` (also `--version`) without
configuration, a database, credentials or network access. Each prints JSON with
the tool name, available module version and Git revision, working-tree modified
flag, Go toolchain, OS and architecture. Local builds fall back to `dev` and
`unknown` when provenance is absent. Git-backed Nix builds embed the flake revision.
Version checks do not register commands or connect to Discord.
