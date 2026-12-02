# BackPack maintenance

- Work on the `main` branch for this project.
- Keep BackPack at the single stable version `v2.0.11`. Do not bump `VERSION` or
  `app.Version`, or create additional version tags or releases, unless the user
  explicitly changes this policy.
- Publish fixes by refreshing the existing `v2.0.11` release with tested assets
  and valid signed checksums. Align its source tag with the published source.
- A source push is not a published runtime update. Verify the public release
  files before reporting a runtime change as released. If GitHub Actions is
  disabled, publish the tested assets directly.
- External core version numbers follow their own repositories; the fixed
  BackPack version does not change their pinned versions.
