# Security policy

## Reporting a vulnerability

Use the repository’s **Security** tab and select **Report a vulnerability** to
send a private report. If private reporting is unavailable, contact a maintainer
privately and request a secure channel. Keep vulnerability details out of public
issues and pull requests while the fix is under review.

Include the affected version or commit, deployment environment, impact and
reproduction steps using a test mailbox. Redact credentials, session cookies,
message content, addresses and attachment data. If credentials were exposed,
revoke them with the provider and rotate affected secrets immediately.

## Supported versions

Security fixes target the latest preview release and the main development branch.
The maintainers will coordinate disclosure with the reporter after a fix is available.

## Deployment

Run one instance per trusted installation. Use a dedicated PostgreSQL database,
explicit mailbox allowlist, isolated encryption key and restricted filesystem
permissions. Keep the server on loopback and use HTTPS for remote access.
Review the [deployment notes](README.md#security-and-privacy) before connecting
a mailbox.
