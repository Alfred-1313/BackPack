# Installing Backpack

## The normal way

To install the latest published binary, run these commands as root:

```bash
curl -fL https://raw.githubusercontent.com/Alfred-1313/BackPack/main/install.sh -o backpack-install.sh &&
  bash backpack-install.sh
```

The installer verifies the archive and installs libpcap if the binary requires it.

To build the current `main` branch, run this command. It reuses a clean checkout
and uses a fresh directory if `backpack-source` is occupied by other files.

```bash
(
  set -e
  as_root=()
  [ "$(id -u)" -eq 0 ] || as_root=(sudo)
  if ! command -v git >/dev/null 2>&1; then
    "${as_root[@]}" apt-get update
    "${as_root[@]}" apt-get install -y --no-install-recommends git ca-certificates
  fi
  repo=https://github.com/Alfred-1313/BackPack.git
  checkout=backpack-source
  if [[ -d "$checkout/.git" && ! -L "$checkout" && ! -L "$checkout/.git" ]] &&
     [[ "$(git -C "$checkout" remote get-url origin 2>/dev/null)" == "$repo" ]] &&
     [[ "$(git -C "$checkout" branch --show-current)" == main ]] &&
     status="$(git -C "$checkout" status --porcelain)" && [[ -z "$status" ]]; then
    git -C "$checkout" pull --ff-only origin main
  else
    if [[ -e "$checkout" || -L "$checkout" ]]; then
      checkout="$(mktemp -d ./backpack-source.XXXXXX)"
      printf 'Using a fresh checkout in %s.\n' "$checkout"
    fi
    git clone --depth 1 --branch main "$repo" "$checkout"
  fi
  cd "$checkout"
  "${as_root[@]}" env BP_BUILD_FROM_SOURCE=1 bash install.sh
)
```

When run in a terminal on a fresh online server, the installer lists the
optional cores with numbers. Enter one or more numbers separated by commas or
spaces. Enter `0` for BackPack alone, or use the listed number for all supported
cores. Invalid input returns to the selector. Ctrl+C stops the installation.

The live board shows which component is downloading or building and which
components succeeded, were skipped, or failed. A requested helper failure does
not prevent the remaining helpers from being tried. The final report and
download details are saved in the root-readable `/var/log/backpack/install.log`.

Set `BP_HELPERS` to a comma-separated list of optional core IDs. A repeat install
keeps the installed cores and adds missing cores only when explicitly requested.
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

---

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
