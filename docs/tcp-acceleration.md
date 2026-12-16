# TCP acceleration

Open **Overview → TCP acceleration**. TCP and Queue show the current kernel settings.
If they show **BBR** and **fq**, BBR is already on. The panel adds a version
only when the running module reports one. Changing the system default affects
new TCP connections. Existing connections can keep their previous algorithm.

## Choose a kernel

- **BBR · current kernel** activates the local implementation without replacing
  the kernel. BackPack tries to load tcp_bbr when needed.
- **BBRv3 · XanMod** uses BBRv3 if the running kernel already provides it.
  Otherwise, on compatible Debian or Ubuntu amd64 hosts, **Install BBRv3** offers
  to add a [XanMod](https://xanmod.org/) kernel. BackPack selects MAIN for CPUs
  supporting x86-64-v2 or LTS for older x86-64 CPUs.
- **Modified BBR**, **Aggressive BBR** and **BBRplus** are different algorithms.
  They need compatible kernel modules. The panel separates unavailable choices
  and keeps their Kharej commands for peers with a compatible kernel.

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
4. Reboot separately when ready. Select the indicated XanMod kernel in GRUB
   if necessary. A reboot interrupts active connections.
5. Check TCP acceleration again. If BBRv3 is available but inactive, choose
   **Enable BBRv3**. The kernel reports the version in
   `/sys/module/tcp_bbr/version` and the active algorithm in
   `/proc/sys/net/ipv4/tcp_congestion_control`. For active BBRv3 expect
   `3` and `bbr`, respectively.

BackPack uses a temporary APT source. It does not configure future XanMod
kernel updates. Plan those updates separately. To revert the kernel, select
the previous boot entry. **Restore server defaults** changes TCP settings only.
