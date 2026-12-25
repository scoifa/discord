# Shaky Bot member guide

Use these slash commands in a guild where Shaky has been installed and registered. Replies are shown only to the member who invoked the command. Event IDs appear in the upcoming lists.

| Command | Options and behavior |
| --- | --- |
| `/event upcoming` | Lists up to five upcoming workshops or other individual events. |
| `/event join` | `id` reserves a seat or joins the waitlist when full. Repeating it keeps the existing registration. |
| `/event leave` | `id` releases a seat or waitlist place. The first waiting member is promoted when a confirmed seat opens before the start. |
| `/event status` | `id` shows whether a registration is confirmed, waitlisted or cancelled. |
| `/event reminder` | `id`, `enable` opt in or out of a DM attempt during the final 30 minutes, for a confirmed seat. Discord DM settings can prevent delivery. |
| `/event feedback` | `id`, `rating` from 1 to 5. Confirmed registrants can rate a non-cancelled event after its start. |
| `/competition upcoming` | Lists upcoming team events and available team places. |
| `/competition register` | `id`, `team` (1–60 characters). Captains can register or rename one team per competition before it starts. |
| `/competition withdraw` | `id` withdraws your team before the start. |
| `/competition leaderboard` | `id` and optional `page`. Lists team IDs and scores, with shared ranks for ties. Captain identities are omitted. |
| `/open-source projects` | Lists public repositories in the configured organization. |
| `/open-source issues` | Finds open public issues labeled `good first issue`. |
| `/open-source pulls` | Finds open public pull requests. |
| `/open-source release` | `repository` is the repository name within the organization. Shows its latest published release. |
| `/discover projects`, `/discover learning`, `/discover competitions` | Optional `topic` filters the reviewed directory of projects, skills, workshops and opportunities. |
| `/opportunities internships`, `/opportunities hackathons` | Optional `topic`, `location`, and `remote` filters for organizer-reviewed external internships and hackathons. Expired listings are hidden, known deadlines sort soonest first, unknown deadlines are labeled explicitly, and stale catalogs display a warning. |
| `/privacy delete` | `confirm:true` removes your registrations, reminder preferences, ratings, and teams and scores you own as captain. |

`/open-source` requires the operator’s `--github-org` setting. `/discover` requires `--community`. `/opportunities` requires `--opportunities` pointing to a reviewed YAML catalog (see [`examples/opportunities.yaml`](../examples/opportunities.yaml)); test changes in a disposable guild before registering live commands. Team members can coordinate rosters, project recruitment, mentor availability and showcases in the relevant Discord channels. Use fictional team names or ask teammates before publishing identifying information.

## Organizer commands

The runtime checks Discord’s **Manage Events** permission, or Administrator if the caller already has it. Assign Manage Events only to trusted event organizers.

| Command | Options and behavior |
| --- | --- |
| `/event-admin create` | `title`, `starts`, `capacity`, optional `description` and `competition`. Use `competition:true` for team registration. Capacity counts seats for regular events and teams for competitions. |
| `/event-admin cancel` | `id` cancels an upcoming event or competition. For regular events, registrants can see the cancellation with `/event status`. |
| `/event-admin feedback` | `id` shows a rating count and average. |
| `/competition-admin score` | `id`, `team` (numeric team ID), `points` (0–1,000,000). Set or correct a score after the start. |

Enter local times as `YYYY-MM-DD HH:MM` in the configured timezone (default Asia/Kolkata), or use RFC 3339 with an explicit offset. Shaky stores application data for the above features. General chat, native Discord messages and role assignments are managed in Discord. Backup handling is described in the [operator runbook](deployment.md#backup-and-restore).

`/event status` privately shows your current waitlist position in the same order used for seat promotion. Positions change as members withdraw or receive seats; they do not guarantee admission. Other members' identities are never included. Confirmed and cancelled registrations retain their existing status replies.
