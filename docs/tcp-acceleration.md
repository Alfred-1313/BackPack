# TCP acceleration

Open **Overview → TCP acceleration**. TCP and Queue show the current kernel settings.
If they show **BBR** and **fq**, BBR is already on. The panel adds a version
only when the running module reports one. Changing the system default affects
new TCP connections. Existing connections can keep their previous algorithm.

## Choose a kernel

- **BBR · current kernel** shows **Prepare BBR** if no usable BBR module is
  registered. Confirm to load the modules. On Ubuntu generic amd64 this can
  install matching modules from the system package sources. Preparation leaves
  the active TCP settings alone.
- Choose **BBR algorithm** and click **Enable**. The list includes only registered
  BBR algorithms that work on a temporary TCP socket. An Ubuntu generic kernel
  may offer just BBR. BackPack does not compile old third-party modules or
  install a Linux 4.x kernel to populate the menu.
- **BBRv3 · XanMod** uses BBRv3 if the running kernel already provides it.
  Otherwise, on compatible Debian or Ubuntu amd64 hosts, **Install BBRv3** offers
  to add a [XanMod](https://xanmod.org/) kernel. BackPack selects MAIN for CPUs
  supporting x86-64-v2 or LTS for older x86-64 CPUs. No second choice is needed.

## Installing BBRv3

1. Take a backup and make sure you can open the provider console and select
   the current kernel in GRUB. Check third-party driver compatibility first.
2. Select **BBRv3 · XanMod**, click **Install BBRv3** and confirm **Install kernel**.
   Alternatively run `sudo backpack network netspeed bbr3` over SSH and review
   both prompts. The panel and CLI share a lock. Wait for APT to finish.
3. BackPack checks the signed repository metadata and package hashes through APT,
   simulates the install and disallows package removals. It checks both the new
   and previous kernel images, initramfs files and GRUB entries. If verification
   fails, resolve the reported problem before rebooting.
4. BackPack saves BBR for the next boot. Reboot separately when ready. Select the indicated XanMod kernel in GRUB
   if necessary. A reboot interrupts active connections.
5. Check TCP acceleration again. If BBRv3 is available but inactive, choose
   **Enable BBRv3**. The kernel reports the version in
   `/sys/module/tcp_bbr/version` and the active algorithm in
   `/proc/sys/net/ipv4/tcp_congestion_control`. For active BBRv3 expect
   `3` and `bbr`, respectively.

BackPack uses a temporary APT source. It does not configure future XanMod
kernel updates. Plan those updates separately.

## Disable, switch or remove BBR

- **Disable BBR** keeps the kernel. BackPack tests a previously saved non-BBR
  algorithm, then CUBIC and Reno, and saves the first working one. It leaves
  the queue alone. To turn BBR back on, select the running kernel and click
  **Enable**. The equivalent SSH commands for standard BBR are
  `sudo backpack network netspeed disable` and `sudo backpack network netspeed enable`.
  **Restore server defaults** can restore BBR if it was the original default.
- BackPack uses one system default for new TCP connections. Optimize and
  BackPack's TCP dialers respect the policy in `/etc/sysctl.d/zz-backpack_tcp.conf`.
  Existing listeners and established connections may retain their original
  settings. See the [Linux TCP settings](https://docs.kernel.org/networking/ip-sysctl.html#tcp-variables).
- Choose **BBRv3 · XanMod** or, when running XanMod, **BBR · distribution kernel**.
  Select an installed kernel and confirm **Switch kernel**. The panel checks
  the versioned entry in the GRUB advanced menu, image and initramfs. It sets
  a version-specific default in `/etc/default/grub.d/99-backpack-bbr.cfg`.
  Review this selection when installing later kernel updates.
- The active kernel keeps serving connections until you reboot. **Not now**
  defers the reboot. **Cancel switch** selects the running kernel for the next
  boot and saves its live TCP settings. Installed packages stay available.
  After rebooting, reopen the panel to verify the kernel and active algorithm.
- Linux supplies standard BBR with its kernel. To remove an extra XanMod
  installation, boot the distribution kernel first. Choose **BBRv3 · XanMod**,
  select the inactive version and confirm **Remove XanMod**. This checks dpkg
  dependencies and removes only that image, its matching headers and XanMod
  meta-package if applicable. It keeps the running distribution kernel selected.

## Install on Kharej

After BackPack verifies the active algorithm or checks a staged XanMod installation,
select **Copy** under **Install on Kharej**. Run the command on Kharej with
BackPack v2.0.72 or later. Copy a new command after each change.

The token carries the architecture, exact kernel release, algorithm and BBR
version if known. It does not grant access. Review the target before approving
any package installation. With a matching kernel, BackPack activates the
selected algorithm if needed. With a different kernel it can offer to install
the requested Ubuntu generic, Debian amd64 or XanMod kernel alongside the
running one. This requires compatible hardware, available packages and a
supported boot setup. Other builds and custom modules may require manual setup.
BackPack stops if it cannot use the exact selection.

After any kernel change, boot the indicated kernel on each affected server
and rerun the command on Kharej to verify. Check **TCP acceleration** on Iran
for the active kernel and algorithm.
