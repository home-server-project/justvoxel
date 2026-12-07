# JustVoxel Security Policy

## Supported channels

Use current official stable appliance images in production.

| Image channel | Security maintenance |
| --- | --- |
| VM stable | Supported |
| HWS stable | Supported |
| VM and HWS testing | Development and validation |
| Development showcase | Development and validation |
| Historical builds | No guaranteed security maintenance |

## Report a vulnerability

Open the [JustVoxel Security Advisories page](https://github.com/home-server-project/justvoxel/security/advisories).
If private vulnerability reporting is enabled, select **Report a vulnerability**,
fill in the form, and submit the private report. If private reporting is
unavailable, contact the maintainers privately and keep vulnerability details
out of public issues.

Include the following information in your report.

- Affected appliance version, image channel, and component
- Description of the vulnerability and its security impact
- Steps to reproduce the issue
- Relevant sanitized evidence
- Suggested mitigation, if available

Coordinate disclosure with the maintainers. Keep credentials, tokens, private
keys, sensitive configuration, and unredacted logs out of published material.

## Security documentation

- [WebUI access and authentication](docs/WEBUI.md)
- [Networking and remote access](docs/NETWORKING.md)
- [AI and API connections](docs/AI-API-CONNECTIONS.md)
- [Management architecture](docs/MANAGEMENT.md)
