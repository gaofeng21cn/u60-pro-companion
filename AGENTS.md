# U60 Pro Companion Development & Agent Instructions

`u60-pro-companion` (`gaofeng21cn/u60-pro-companion`) provides local management, cellular/thermal telemetry, SMS/network tooling, and companion desktop/mobile utilities for the ZTE U60 Pro 5G portable router.

## Ownership & Boundaries

- **Local Device Control Only**: Communicates directly with the user's own router over local USB/Wi-Fi LAN endpoints configured at runtime. Never hardcode device admin passwords, SIM/IMSI/IMEI identifiers, Wi-Fi PSKs, or personal LAN IPs in tracked files.
- **License Compliance**: Distributed under `GPL-3.0-or-later`; preserve license notices and third-party attributions across derivative modules.
- **Zero Private Disclosure**: Use synthetic fixture payloads and RFC 5737 / RFC 2606 example addresses in all unit tests and documentation.

## Local Verification

Run the project's test and build checks for touched modules before committing or opening a pull request, and verify `git diff --check` is clean.
