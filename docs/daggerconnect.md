# DaggerConnect Free

<div dir="rtl">

**خلاصهٔ فارسی**

نسخهٔ نصب‌شدهٔ DaggerConnect را در Health Check ببینید. گزینهٔ Check update نسخهٔ پایدار را بررسی می‌کند. بسته‌های لینوکس amd64 این هسته امضای دیجیتال دارند.

</div>

BackPack uses signed Linux amd64 releases from
[Alfred-1313/DaggerConnect](https://github.com/Alfred-1313/DaggerConnect/releases).
Health Check shows the installed version. **DaggerConnect â†’ Check update**
checks the latest stable Free release. The first installation from the
repository is offered even if the same version was installed manually.

## Installation

On Linux amd64, the installer from BackPack's `main` branch automatically
downloads and verifies DaggerConnect Free from the public repository.
On an existing BackPack installation, run `sudo backpack daggerconnect install`.
The same public releases are used by Health Check and by the command shown
for Kharej.

## Activation

Running Free tunnels switch to the selected core the next time they start.
BackPack retains each signed release in its own directory. The licensed
DaggerConnect launcher (`launcher-v1.4.1`) is also mirrored and verified from
[Alfred-1313/DaggerConnect](https://github.com/Alfred-1313/DaggerConnect/releases/tag/launcher-v1.4.1)
with its own installation and configuration path.

A signed release can be selected directly with
`sudo backpack daggerconnect update v4.3.1-free`. Verify the tag shown in the
panel before applying the same version on Kharej.

The v4.3.1 package includes the supplied executable and its private glibc
runtime. BackPack verifies the signed checksums, the runtime manifest and
every extracted library before activating the release. Both endpoints must
use the same core build. The bundled install script is included for reference.
BackPack generates the configuration and manages the process directly.

For TUN profiles, BackPack scopes the core's automatic ICMP echo-reply suppression
to kernel-generated replies without a userspace socket owner. Other tunnel
processes can keep sending their own ICMP packets during a simultaneous test.
The core executable and its packet format are unchanged.
