# Updates & rollback

Choose **Update** (option 8) in the terminal menu to install the newest
published release from the fork. The menu and web panel are part of the same
binary. The update verifies the release, takes a restore point, then reloads
the running web panel. Running tunnels pick up the new binary on their next
restart. The same version can receive a refreshed build. The updater compares
the installed binary with the binary hash in the signed release checksum file.

BackPack uses one stable version, **v2.0.11**, developed on **main**. Keep
`VERSION` and `app.Version` unchanged; fixes refresh the existing release rather
than creating additional version tags or releases.

For maintainers, pushing to `main` requests the Release workflow, which refreshes
the Linux amd64 archive, installer and signed checksums after the test suite
passes. Actions must be enabled; otherwise publish and verify the tested assets
directly. A source push alone is not a completed publication. The workflow pins
v2.0.11, links the exact source commit in the release notes and aligns its source
tag after publishing, so the Source code download includes the published changes.

Re-running the installer also restarts an already running web panel so it
serves the installed build immediately. A stopped panel stays stopped. If the
panel restart fails, the installer restores the previous binary and reports
the failure. Existing tunnel processes continue until their next restart.

In the panel, open **Overview → Health Check → BackPack → Check update**, then
install the build from **Maintenance**.

To update from the terminal on Kharej:

```bash
sudo backpack -update
```

Through the terminal, the new build is used by running tunnels the next time
they restart. On earlier builds, run `sudo backpack` and choose **Update (8)**.

## How it downloads

**Direct from GitHub, or through a tunnel peer** when this server cannot reach
GitHub itself. Both paths terminate TLS at GitHub, so the download is verified
against the release's published **SHA-256** and its publisher signature.

**An archive that cannot be verified is refused, not installed.** A server that
can reach neither path installs offline instead — see the offline install
section in the main README.

## Safety net

Before touching anything, Update saves a **restore point**. After installing it
checks the web panel and restores the previous binary if the panel fails to restart.
Use **Manage → Update Tools → Restore Points** for a manual rollback.

## Channels

Follow **stable** (default) or **beta** under **Manage → Update Tools → Release Channel**.

## Upgrading a very old install

From a clone-based install (≤ v1.2.0): run Update once; after that it is
release-based.

---

<div dir="rtl">

## خلاصهٔ فارسی

با انتخاب **Update** (گزینهٔ ۸) از منوی ترمینال، آخرین ریلیز فورک نصب می‌شود. پنل و منو همزمان به‌روز می‌شوند و تونل‌های فعال به کارشان ادامه می‌دهند.

**چطور دانلود می‌کند:** مستقیم از گیت‌هاب، یا **از طریق یک تونل** وقتی خود این
سرور به گیت‌هاب دسترسی ندارد. هر دو مسیر TLS را در گیت‌هاب terminate می‌کنند، پس
دانلود با **SHA-256** منتشرشدهٔ ریلیز تأیید می‌شود.
**آرشیوی که تأیید نشود نصب نمی‌شود، رد می‌شود.**

**تور ایمنی:** قبل از دست زدن به چیزی یک **restore point** ذخیره می‌کند، بعد از
نصب نتیجه را health-check می‌کند و **اگر چیزی بالا نیامد خودش برمی‌گردد عقب**.
دستی هم می‌شود از `Manage → Update Tools → Restore Points` برگشت.

**کانال:** پیش‌فرض **stable**؛ اگر بخواهی pre-release‌ها را هم بگیری، از
`Manage → Update Tools → Release Channel` روی **beta** بگذار.

سروری که به هیچ‌کدام دسترسی ندارد، [آفلاین نصب می‌کند](install.md).

</div>

---
[← Back to the docs index](README.md)

---

*Last verified against Backpack v2.0.0.*
