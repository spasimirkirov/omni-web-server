# Security policy

## Supported versions

Only the [latest release](https://github.com/spasimirkirov/omni-web-server/releases)
gets security fixes. The dashboard tells you when there is a newer one.

## Reporting a vulnerability

Please do not open a public issue. Use
[Report a vulnerability](https://github.com/spasimirkirov/omni-web-server/security/advisories/new),
which only the maintainer can read. Say which version you use, how to reproduce
the problem and what an attacker could do with it.

You get a first answer within 14 days. When the problem is confirmed, a fixed
release and a public advisory follow; you are credited unless you prefer not to be.

## What counts

Omni Web Server is for development on your own PC, not for hosting public sites.
These are the lines it should hold:

- Web pages, other users of the PC and other devices must not be able to control
  the server: its API listens on `127.0.0.1` only and needs a key that is new on
  every start. Programs running under your own user account can read that key.
- MySQL, Redis and Mailpit listen on this PC only.
- Apache answers other devices on your network when Windows Firewall lets them
  through, so that you can test on a phone.

Problems in Apache, PHP, MySQL and the other installed programs belong to their
own projects, unless the way Omni Web Server sets them up causes them.
