# Security Policy

## Supported Versions

Only the latest published release of Bumped is supported with security updates. Please upgrade to the latest release before reporting an issue that may already be fixed.

## Reporting a Vulnerability

Please report suspected vulnerabilities **privately** using [GitHub private vulnerability reporting](https://github.com/jcardarelli/bumped/security/advisories/new). Do not open a public issue or pull request for an undisclosed vulnerability.

Include, where possible:

- The affected version, commit, or image tag
- A description of the impact and attack scenario
- Minimal reproduction steps or a proof of concept
- Any suggested mitigation

We aim to acknowledge reports within 7 days. We will coordinate triage, a fix, and disclosure timing with you through the private advisory. Bumped is an open-source project and does not currently offer a paid bug bounty.

## Deployment Note

Bumped does not provide built-in authentication. If you expose it beyond a trusted network, put it behind an appropriate authenticating reverse proxy and restrict access to the API and database.
