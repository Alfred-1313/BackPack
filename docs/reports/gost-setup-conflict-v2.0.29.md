# GOST Setup name conflicts — v2.0.29

An existing native GOST instance previously surfaced Python's `File exists`
exception. Setup now returns a validated conflict identity, and the CLI prints:

```text
  Backpack · setup link
  ✕ GOST tunnel "DE-Static" already exists.
    Choose another name on Iran or remove the existing tunnel.
```

The conflict remains a failure on stderr with a nonzero exit code. ANSI color
is optional. The report does not print the Setup token or internal filesystem
path. Other error types retain their existing handling.

The check precedes the core/port checks and preserves existing configurations,
same-name files, dangling links and orphaned service units. Exclusive creation
still guards directory/unit races. It does not silently replace another tunnel
or introduce a new peer-transfer behavior.

Validation on 2026-12-06:

- CLI regression tests passed in an isolated Linux VM, including exact compact
  output, color fallback, stderr/exit status and token/path omission. Existing
  Setup and removal report tests passed too.
- Native Python setup tests passed on Windows and Linux for both GOST versions,
  both setup/join actions and three existing-resource kinds (12 cases), checking
  that saved data remains unchanged and no core or port operation is reached.
- The installed-core GOST 2/3 regression tests passed on Finland. The temporary
  test executable/workspace was removed afterwards; no owner tunnel was changed.
- The final Linux binary passed its version smoke check as v2.0.29.

See TR-11 in [the transmission rules](../transmission-rules.md).
