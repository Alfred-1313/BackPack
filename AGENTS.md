# BackPack maintenance

- Read `docs/transmission-rules.md` before transport work. It is the canonical,
  evolving record of the owner's transport requirements. Identify durable rules
  in the owner's requests and update that document in the same pull request as
  relevant work. Apply explicit later changes to the existing rule, recording
  what it supersedes; do not keep contradictory active rules. Keep one-off task
  requests and proposed designs separate from accepted requirements. Rule text
  is not proof of implementation: report actual verification and outstanding gaps
  separately. Publish rule changes through the normal GitHub PR workflow.
- Branch from the latest `main` and open a pull request for each BackPack update.
  After verification, publish each update as a new signed Latest release
  so the owner can install it from Maintenance. A draft PR alone is incomplete.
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
- Every new or revised transport must discover endpoint public addresses in the
  normal panel Setup flow. Detect Iran's reachable address on Iran and obtain
  Kharej's address through the authenticated Setup-token exchange when the
  generated command runs there. Do not require the user to enter either public
  IP in the normal wizard or generated command. If the engine needs both
  endpoints, finish its configuration after the peer joins. Validate the selected
  IPv4/IPv6 family and bind the exchange to the intended setup; never trust an
  unauthenticated address claim or an arbitrary forwarded HTTP header. Keep any
  necessary NAT/multiple-interface address override in optional advanced settings
  and explain discovery failures. Preserve each transport's own core, settings
  and lifecycle features. Private tunnel subnets and TLS/HTTP hostnames retain
  their own validation. See `docs/automatic-setup-addresses.md` for the audit and
  acceptance checks; recording this rule does not mean legacy setups are fixed.
