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

## Recommended deployment

- Administer JustVoxel from trusted devices on a trusted local network or an encrypted private network with restricted access. The default WebUI uses unencrypted HTTP. Never expose TCP port `8099` directly to the public Internet.
- For public Minecraft gameplay, expose only the required game ports or use a dedicated game tunnel. Keep administration private.
- Enable optional integrations only as needed and grant the minimum permissions required. Keep JustVoxel and Minecraft components updated.
- For better data protection, configure JustVoxel backups to use a separate storage device, such as a secondary drive, USB storage, or an SMB/NFS network share. Periodically verify that you can restore your backups.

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
