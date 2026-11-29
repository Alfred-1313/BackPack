# DaggerConnect Free

BackPack uses signed Linux amd64 releases from
[Alfred-1313/DaggerConnect](https://github.com/Alfred-1313/DaggerConnect/releases).
Health Check shows the installed version. **DaggerConnect → Check update**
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
DaggerConnect launcher has its own installation and configuration path.

A signed release can be selected directly with
`sudo backpack daggerconnect update v5.0.0-free`. Verify the tag shown in the
panel before applying the same version on Kharej.
