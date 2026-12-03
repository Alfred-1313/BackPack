# Installing Backpack

## The normal way

To install the latest published binary, run these commands as root:

```bash
curl -fL https://raw.githubusercontent.com/Alfred-1313/BackPack/main/install.sh -o backpack-install.sh &&
  bash backpack-install.sh
```

The installer verifies the archive and installs libpcap if the binary requires it.

To deliberately build the current `main` branch, run this command from your home directory.
It requires curl and installs Git on Debian or Ubuntu if Git is missing.
It reuses a clean checkout and creates a separate directory if
`backpack-source` already contains other files.

```bash
curl -fsSLO https://raw.githubusercontent.com/Alfred-1313/BackPack/main/install-source.sh && BP_BUILD_FROM_SOURCE=1 bash install-source.sh
```

In a terminal, the installer opens with **Install**, **Mirror**, and **DNS**.
Install opens the core selector or the saved installation on a retry.
**Mirror** ranks the supplied Ubuntu mirrors by package-index download speed
and checks the selected source with APT before applying it. **DNS** shows the
configured resolvers and ranks the supplied candidates by DNS response time.
Review the proposed resolver list and confirm to apply it. Both tools save
existing configuration files in `/root/BackPack/backups/network` before replacing them.

Use the arrow keys or Tab to move, Enter to select, and Esc to go back. The
numbered shortcuts also work. Press G to open the optional Gum picker if
`gum` is already on your PATH. Set `NO_COLOR=1` for a color-free display.

The core selector shows BackPack under **Included cores**, together with
sing-box and NaiveProxy on supported online installs. Included cores have no
individual shortcuts. Enter `0` to install the included set, or enter optional
core numbers separated by commas or spaces to install them alongside it.
**All optional cores** adds every supported optional core. Invalid input
returns to the selector.
Ctrl+C stops the installation.
On smaller terminals, use the numbered Next and Back options to browse the list.
Selecting NaiveProxy in helper-only mode also installs sing-box if it is
missing. BackPack uses sing-box at the server end of its Naive tunnel.

The live board installs one component at a time and shows its GitHub repository,
named dependency/build/download stage, and final result. `Get:` lines belong to
OS package indexes or dependencies. If one requested core fails, installation
continues with the next one. The full APT output and installation report are
saved in `/var/log/backpack/install.log`.

Set `BP_HELPERS` to a comma-separated list of optional core IDs for unattended use.
Interactive reruns show installed cores in green with an `Installed` label.
When you select optional cores, the installer reuses a working BackPack and
downloads only missing cores. On a fresh server it installs BackPack first.
Choose `0` to install or update BackPack and fill in any missing default cores.
DaggerConnect has one entry. The older
`daggerconnect` selection ID is accepted as an alias of `dagger-free`.

If SSH disconnects or a download is interrupted, reconnect and run the same
installer. Choose **Continue saved setup** to keep the original core
selection, skip verified installed components, and resume partial downloads when
the download server supports byte ranges. If the asset has changed or the server
does not support resuming, the installer downloads that file again. Choose
**Choose cores again** to change the selection. Completed downloads from the
interrupted installation can still be reused after their checksum is verified.
On unattended runs, the same selection resumes automatically. Set
`BP_INSTALL_RESUME=1` to require the saved installation or `BP_INSTALL_RESUME=0`
to start a fresh one. Saved progress is cleared after a successful installation.

After a successful interactive installation, BackPack opens its menu.
On Debian and Ubuntu, the installer installs missing source build dependencies, including the libpcap development headers.
If you are already root, use `BP_BUILD_FROM_SOURCE=1 bash install.sh` inside the checkout.

Reopen the menu any time with:

```bash
sudo backpack
```

The installer stages release downloads temporarily under `/root/BackPack`.
Backups live in `/root/BackPack/backups` and tunnel configs in `/etc/backpack`. See
[server layout](server-layout.md).

Rerun the same command to retry or update a source installation.

### Switching from the original BackPack

Run the normal fork installer on the same server. It detects a standard
installation from `AminMGMT/BackPack` and validates the tunnel configurations
with the fork before replacing the binary. If a configuration fails validation,
the installer names the file and keeps the original build installed.

The installer saves the original executable, configuration, and systemd unit
files under `/root/BackPack/backups/pre-fork.*`. The fork uses the existing
tunnel files and panel settings in `/etc/backpack`. The active web panel
restarts on the new build. The running tunnel processes pick up the fork at
their next restart. The installer restores the old executable if the panel
fails to start.

---

## C-Tunnel

Install the Linux amd64 helper from **Overview → Health check → C-Tunnel**,
from the installer core picker, or with `sudo backpack ctunnel install`.
Use the Setup command from Add a tunnel to install the matching end on Kharej.

UDP Mux and Gaming KCP can run in Direct or Reverse. The listening end
uses a UDP tunnel port. Each forwarding rule carries TCP and UDP, and
accepts a port or a pair such as `443=8443`. Both ends receive the chosen
C-Tunnel profile and shared token.

Based on C-Tunnel by CIAUB
https://github.com/CIAUB/C-Tunnel

## GOST v3 helper

On both Linux amd64 or arm64 servers, run the installer from the fork checkout
with the optional helper enabled.

```bash
sudo env BP_BUILD_FROM_SOURCE=1 BP_HELPERS=gost bash install.sh
```

The installer checks the official GOST v3.2.6 archive against a pinned SHA-256
digest and installs the executable in a versioned directory. See the
[GOST setup steps](transports.md#gost-v3-relay-over-tls).

---

## Offline install (the server cannot reach GitHub)

Download the release on any machine **with** internet, copy it to the server, and
install it there. Nothing is fetched from the VPS.

![Offline install](../img/offline-install.gif)

If the [fork's releases page](https://github.com/Alfred-1313/BackPack/releases) has
a binary release, download its archive for the server's architecture. Run `uname -m`:
`x86_64` → `backpack_linux_amd64.tar.gz`, `aarch64` → `backpack_linux_arm64.tar.gz`.

### With the installer (recommended)

It also records the layout for the uninstaller. Download `install.sh` and
`SHA256SUMS` alongside the archive, put all three in the **same folder** on the
VPS, and run it. It finds the local archive, verifies it against `SHA256SUMS`,
and never touches the network. If the selected release uses a shared libpcap,
install the distribution's libpcap runtime package from your offline media first:

```bash
scp install.sh SHA256SUMS backpack_linux_amd64.tar.gz root@SERVER_IP:/root/
ssh root@SERVER_IP "cd /root && bash install.sh"
```

### By hand

Upload the archive to the server, then as root:

```bash
sha256sum backpack_linux_amd64.tar.gz        # compare against SHA256SUMS
tar xzf backpack_linux_amd64.tar.gz
mkdir -p /etc/backpack /root/BackPack/backups
install -m 0755 backpack /usr/local/bin/backpack
echo /root/BackPack > /etc/backpack/install_path
sudo backpack
```

The `install_path` line is what the built-in uninstaller reads to know what to
remove; skip it and everything still runs, but uninstalling has to be done by
hand. `install -m 0755` already sets the executable bit, so no `chmod` is needed.

### Updating offline

The same way: repeat the steps with the newer archive. `install` replaces the
binary in place, and your tunnels in `/etc/backpack` are untouched. Restart them
afterwards with `sudo backpack` → **Manage → Restart ALL**.

---

## Updating online

The fork's source update uses the checkout above. **Main menu → 8) Update** follows
the original BackPack releases. It downloads a release, verifies it against the
published SHA-256, installs it, and **rolls back automatically** if a tunnel does
not come back up. Anything that cannot be verified is refused rather than
installed. [More](updates.md).

## Uninstalling

**Main menu → 9) Uninstall** removes everything Backpack installed.

---

<div dir="rtl">

## خلاصهٔ فارسی

**نصب عادی** شاخهٔ `main` فورک را کلون کن و دستور بالا را برای ساخت از سورس
اجرا کن. بعداً با `sudo backpack` منو را باز کن.

**نصب آفلاین (سروری که به گیت‌هاب دسترسی ندارد):** فایل ریلیز را روی یک ماشین با
اینترنت دانلود کن و به سرور کپی کن. با `uname -m` معماری را ببین: `x86_64` یعنی
amd64 و `aarch64` یعنی arm64. بهترین راه این است که `install.sh` و `SHA256SUMS`
را هم کنار آرشیو در **یک پوشه** بگذاری و اسکریپت را اجرا کنی — خودش فایل محلی را
پیدا و تأیید می‌کند و اصلاً به شبکه دست نمی‌زند. روش دستی هم در بالا آمده؛ فقط
یادت باشد خط `install_path` را بنویسی، چون حذف‌کنندهٔ داخلی از روی آن می‌فهمد چه
چیزی را پاک کند.

**آپدیت:** از منوی اصلی گزینهٔ ۸ — با تأیید SHA-256 و **بازگشت خودکار** اگر تونل
بالا نیامد. آپدیت آفلاین هم همان مراحل نصب با آرشیو جدید است و کانفیگ‌های
`/etc/backpack` دست‌نخورده می‌مانند.

</div>

---
[← Back to the docs index](README.md)

---

*Last verified against Backpack v2.0.0.*
