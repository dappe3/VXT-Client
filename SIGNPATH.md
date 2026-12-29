# SignPath preparation (not yet configured)

1. Confirm ownership and compatible licenses for original code, artwork and third-party components. Review Minecraft terms and the local-profile authentication behavior.
2. Publish the source and run the Windows build workflow successfully.
3. Enable private vulnerability reporting and configure repository access controls.
4. Review current Foundation eligibility and apply at https://signpath.org/.
5. After approval, configure the SignPath organization, project, artifact configuration and signing policy. Use the integration instructions supplied by SignPath for GitHub Actions. Store any API token in GitHub Actions secrets, never in source. Restrict signing to approved release builds, not pull requests.
6. Verify signed artifacts using Get-AuthenticodeSignature on Windows. Publish only verified release artifacts.

No SignPath credentials or identifiers have been supplied; this repository deliberately does not submit signing requests. Approval and SmartScreen reputation are not guaranteed.
