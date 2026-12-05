# Updates & rollback

Choose **Update** (option 8) in the terminal menu to install the newest
published BackPack release. The menu and web panel are part of the same
binary. The update verifies the release, takes a restore point and restarts
the active tunnels on the new binary. It checks that they come back up before
reloading a running web panel.

Each published BackPack update gets its own version. After `v2.0.11`, the next
patch is `v2.0.12`. GitHub keeps the earlier releases, their signed files and
the tags that identify their source.

For maintainers, change `VERSION` and `app.Version` together and push the
version bump to `main`. The Release workflow builds and publishes that new tag
from the tested commit. If Actions is disabled, publish the tested and signed
assets directly under the new tag. A source push alone is not a release.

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

The terminal and panel use the same updater. On earlier builds, run
`sudo backpack` and choose **Update (8)**.

## How it downloads

**Direct from GitHub, or through a tunnel peer** when this server cannot reach
GitHub itself. Both paths terminate TLS at GitHub, so the download is verified
against the release's published **SHA-256** and its publisher signature.

**An archive that cannot be verified is refused, not installed.** A server that
can reach neither path installs offline instead — see the offline install
section in the main README.

## Safety net

Before touching anything, Update saves a **restore point**. After installing it
checks the restarted tunnels and restores the previous build if they fail to start.
In the panel, open the **Restore points** tab in **Maintenance** to roll back
to a saved build. From the terminal, use **Manage → Update Tools → Restore Points**.

## Channels

Follow **stable** (default) or **beta** under **Manage → Update Tools → Release Channel**.

## Upgrading a very old install

From a clone-based install (≤ v1.2.0): run Update once; after that it is
release-based.

---

<div dir="rtl">

## خلاصهٔ فارسی

با انتخاب **Update** (گزینهٔ ۸) از منوی ترمینال، آخرین ریلیز BackPack نصب می‌شود. پنل و منو همزمان به‌روز می‌شوند و تونل‌های فعال به کارشان ادامه می‌دهند.

**چطور دانلود می‌کند:** مستقیم از گیت‌هاب، یا **از طریق یک تونل** وقتی خود این
سرور به گیت‌هاب دسترسی ندارد. هر دو مسیر TLS را در گیت‌هاب terminate می‌کنند، پس
دانلود با **SHA-256** منتشرشدهٔ ریلیز تأیید می‌شود.
**آرشیوی که تأیید نشود نصب نمی‌شود، رد می‌شود.**

**تور ایمنی:** قبل از دست زدن به چیزی یک **restore point** ذخیره می‌کند، بعد از
نصب نتیجه را health-check می‌کند و **اگر چیزی بالا نیامد خودش برمی‌گردد عقب**.
در پنل از تب **Restore points** در **Maintenance** به بیلد ذخیره‌شده برگرد.
در ترمینال هم مسیر `Manage → Update Tools → Restore Points` در دسترس است.
هر آپدیت شمارهٔ خودش را می‌گیرد و ریلیزهای قبلی روی GitHub می‌مانند.

**کانال:** پیش‌فرض **stable**؛ اگر بخواهی pre-release‌ها را هم بگیری، از
`Manage → Update Tools → Release Channel` روی **beta** بگذار.

سروری که به هیچ‌کدام دسترسی ندارد، [آفلاین نصب می‌کند](install.md).

</div>

---
[← Back to the docs index](README.md)

---

*Last verified against Backpack v2.0.0.*
