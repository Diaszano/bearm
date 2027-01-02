# Recovery

Bearm records every completed trash move as an append-only lifecycle event.
Use Bearm's native commands to inspect and recover those items.

## List Active Items

```bash
bearm list
bearm list --limit 20
bearm list --json
```

Text output contains the item ID, deletion time, and original path. JSON output
contains the complete active `TrashRecord`, including its operation ID and
backend.

## Restore

Restore one or more item IDs:

```bash
bearm restore ITEM_ID
bearm restore ITEM_ID_1 ITEM_ID_2
```

Restore every active item from one operation:

```bash
bearm restore --operation OPERATION_ID
```

Restore the most recent active operation:

```bash
bearm restore --last
```

The default `fail` collision policy leaves both the existing original path and
the trash item untouched. Set `restore.collision_policy = "rename"` to recover
to a unique `.restored.N` sibling. The current native command rejects
unconfirmed overwrite policy.

Restoring appends a `restored` event; historical `trashed` events are not
rewritten.

## Purge

Purge permanently deletes selected active trash items:

```bash
bearm purge ITEM_ID
bearm purge ITEM_ID --yes
bearm purge --operation OPERATION_ID
bearm purge --last
```

Without `--yes`, Bearm prompts on standard error. Declining leaves every item
unchanged. Purge is available only in native mode; compatibility-mode removal
cannot permanently delete a Bearm-managed trash item.

Purge appends a `purged` event after permanent deletion. Treat `--yes` as an
irreversible operation.

## Diagnose History

```bash
bearm doctor [--json] [--repair | --reconcile | --compact]
```

By default, doctor is non-mutating. It reports:

- an incomplete trailing journal line;
- an active record whose trash item is missing;
- orphan Bearm trash items or sidecar metadata.

Optional maintenance flags:

- `--repair`: repairs a damaged incomplete trailing journal line safely.
- `--reconcile`: marks active records whose trash items are missing (for
  example, after restoring a file via macOS Finder **Put Back**).
- `--compact`: compacts the journal after maintenance.

## Journal Locations

- Linux: `$XDG_STATE_HOME/bearm/journal.jsonl`, falling back to
  `$HOME/.local/state/bearm/journal.jsonl`.
- macOS:
  `$HOME/Library/Application Support/Bearm/state/journal.jsonl`.

`BEARM_STATE_HOME` replaces the platform state root and must be absolute.

Journal writes use an exclusive lock, one JSON object per line, and `fsync`.
Records contain paths and lifecycle metadata but never file contents.

## macOS Finder

With `trash.macos_method = "auto"` (default) or `"finder"`, non-symlink items
moved inside a non-root, non-SSH Aqua GUI session use batched Finder JXA
(`/usr/bin/osascript -l JavaScript - <paths...>`) so Finder records native
**Put Back** metadata. Symlinks are always moved via `direct`
(`RenameNoReplace`).

If Finder Automation permission is denied (`-1743`), grant access in
**System Settings > Privacy & Security > Automation > \<Terminal\> > Finder**
or set `trash.macos_method = "native"`. In `"auto"` mode, Bearm falls back to
`NSFileManager.trashItemAtURL` (`purego`) and then `direct`.

If you restore a file directly from Finder using **Put Back**, run
`bearm doctor --reconcile` to sync Bearm's journal.

## Manual Incident Procedure

If `bearm doctor` reports a missing item or incomplete journal:

1. Stop running restore or purge commands against the affected item.
2. Copy the journal and relevant trash metadata to a safe diagnostic
   directory.
3. Record `bearm version`, the operating system, and the doctor output.
4. Inspect paths without editing or truncating the original journal.
5. Report the issue through the private security process when data exposure or
   unsafe deletion is possible.
