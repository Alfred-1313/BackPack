# DaggerConnect Free

BackPack uses signed Linux amd64 releases from
[Alfred-1313/DaggerConnect](https://github.com/Alfred-1313/DaggerConnect/releases).
Health Check shows the installed version. **DaggerConnect → Check update**
checks the latest stable Free release. The first installation from the
repository is offered even if the same version was installed manually.

## GitHub access

Create a [fine-grained GitHub token](https://github.com/settings/personal-access-tokens/new)
with access only to the DaggerConnect repository and **Contents: Read-only**.
Set it up on each Linux amd64 server that will download DaggerConnect Free.
Use Bash on the server and paste the token at the hidden terminal prompt.

```bash
IFS= read -rs -p 'DaggerConnect GitHub token: ' dagger_token
printf '\n' >&2
printf '%s\n' "$dagger_token" | sudo backpack daggerconnect access
unset dagger_token
```

BackPack validates the token against GitHub and saves it in
`/etc/backpack-credentials/dagger-github.token` with mode 0600, outside the panel backup directory. The panel checks the
release using the server's token. The command shown for Kharej contains only the tag.

For new or automated Linux amd64 installations, provision that token file
with mode 0600 before invoking the installer. The installer selects
DaggerConnect Free automatically when the file is present. Set
`BP_DAGGER_GITHUB_TOKEN_FILE` if the installer should read a different
private token file. Keep that file outside the tunnel configuration directory.
On an existing BackPack installation, run
`sudo backpack daggerconnect install` to install the release.

## Activation

Running Free tunnels switch to the selected core the next time they start.
BackPack retains each signed release in its own directory. The licensed
DaggerConnect launcher has its own installation and configuration path.

A signed release can be selected directly with
`sudo backpack daggerconnect update v5.0.0-free`. Verify the tag shown in the
panel before applying the same version on Kharej.
