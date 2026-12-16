# Clean installation verification

<div dir="rtl">

**خلاصهٔ فارسی**

این گزارش آزمون نصب روی اوبونتوی ۲۴٫۰۴ خام در ۲ دسامبر ۲۰۲۶ است. آزمون شامل ورود گزینهٔ نامعتبر و سپس انتخاب همهٔ هسته‌های پشتیبانی‌شده بود.

</div>

Verified on 2026-12-02 using a fresh `ubuntu:24.04` amd64 container with no
BackPack installation or helper directory. Only curl and CA certificates were
prepared before running the installer. The interactive test entered an invalid
choice, then selected **All supported cores** from the restored numbered menu.

The final report was `Ready 16 | Failed 0 | Skipped 0`, with exit status 0.
The BackPack stable archive came from this fork's GitHub release; no Go download
or source compilation ran. Optional cores installed sequentially.

| Component | Verified version | Result |
| --- | --- | --- |
| BackPack | v2.0.11 | Installed |
| Backhaul | v2.0.3 | Installed |
| WaterWall | v1.6.0 | Installed |
| DaggerConnect | v4.3.1-free | Installed; one menu entry |
| PenguTunnel | v6.2.1-offline-fix1 | Installed |
| Pahlavi | r00191506e7c1 | Installed |
| Paqet | v2.5.0 | Installed |
| UDP Padder | v1.8 | Installed |
| OmniTunnel | v0.1.0 | Already included in BackPack |
| GOST 3 | v3.2.6 | Installed |
| GOST 2 | v2.12.0 | Installed |
| Xray | v26.11.9 | Installed from XTLS/Xray-core |
| sing-box | v1.14.7 | Installed from SagerNet/sing-box |
| NaiveProxy | 154.0.8037.49 | Installed; version command succeeded |
| Matrix (Tinc) | v1.0.37 | Installed |
| Easy-Mesh v2 | v2.6.4 | Installed |

The initial clean run exposed a missing `xz` prerequisite for NaiveProxy. The
installer now installs that package before extraction and checks the extracted
core's version before publishing its directory. The final clean run used this
fix. Installed-core checks passed for all entries, and shared-library inspection
found no missing dependencies in the installed executables.

Installer regression tests cover selection after invalid input, selection on
repeat installs, sequential downloads, both DaggerConnect selection aliases
installing one core, release-first bootstrap behavior, explicit source builds,
checksum rejection, and panel restart rollback.

This verifies installation on Ubuntu 24.04 amd64. Tunnel connectivity, forwarding,
kernel capabilities, licensing during tunnel startup, and other operating systems
require their own runtime checks.
