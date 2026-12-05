# BackPack maintenance

- Branch from the latest `main` and open a pull request for each BackPack update.
  Wait for the owner's approval before publishing a release as latest.
- Give each published BackPack update a new version. Increment the patch for
  ordinary fixes (`v2.0.11`, `v2.0.12`, `v2.0.13`) and keep `VERSION`,
  `app.Version`, the changelog and the release tag aligned.
- Publish tested assets and signed checksums under a new tag pointing to the
  tested commit. Keep every existing release, its assets and its source tag
  available. Never reuse, move or delete a published tag or replace its assets.
- If an update fails, restore the previous build from the Restore points tab in
  Maintenance. Use the prior release's source to investigate and publish the fix as
  another new version.
- A source push is not a published runtime update. Verify the public release
  files before reporting a runtime change as released. If GitHub Actions is
  disabled, publish the tested assets directly.
- External cores keep the version policy of their own repositories.
