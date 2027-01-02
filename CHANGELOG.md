# Changelog

What changed for users in each version. Versions follow
[Semantic Versioning](https://semver.org/).

## 1.11.1

### Fixed

- Updating WSL failed with "administrator privileges are required". Windows now
  asks for permission and the update goes on.

## 1.11.0

### Added

- **PostgreSQL 18** next to MySQL. Install it on the Overview tab; only this PC can
  connect, with the user `postgres` and no password. The Databases tab, the daily
  backup, restoring and New project work with both servers, and `psql`, `pg_dump`
  and `pg_restore` are on PATH. Also `ows install postgres`, `ows db --pgsql …` and
  `ows new … --db-server pgsql`.
- **Updates tab.** All updates in one place: Omni Web Server, the services, PHP,
  Composer and the programs from the Tools tab. The number next to its name is how
  many there are; no number means nothing to update. **Update all** installs them
  one after another and now includes Composer and the programs.
- **Node.js per project.** Projects with a `package.json` have a Node menu next to
  the PHP one. The chosen version is downloaded from nodejs.org (checked by
  SHA-256) and used by the project's terminal, queue and scheduler; the Node.js of
  the PC stays as it is. A `.nvmrc` or `.node-version` in the project counts too.

### Changed

- The daily check for updates also asks winget about the programs on the Tools tab.
- **Roomier dashboard.** The pages use the width of the window, buttons and menus
  have the same size, every checkbox is a toggle, and each project has its menus
  and buttons on one line, in columns, with its toggles below.
- A project whose type is not recognised has no badge; it was shown as "php".

## 1.10.0

### Added

- **Databases tab** with backups: back up one database or all of them, restore a
  backup, and a daily backup that keeps the last 7 of each database (on by
  default). Before a restore the current database is backed up, and it comes back
  when the restore fails. Also `ows db backup`, `db backups` and `db restore`.
- **Check before Share:** a question lists what strangers could see, such as
  `APP_DEBUG`, Adminer or a project without a public folder.
- **No Windows prompt for new projects.** A small helper updates the hosts file and
  the DNS rule, so the server needs no administrator rights. It accepts only names
  that never belong to a real site, such as `.test` and `.local`; for another
  suffix Windows still asks. Not part of the portable zip.

- **Queue and Scheduler** switches for Laravel projects: `queue:listen` and
  `schedule:work` run with the project's PHP version while the sites run, start
  again after a crash, and have their own logs.

### Fixed

- Enter in a dialog with a field confirms it; before, it pressed Cancel.
- New projects get the right address (`APP_URL`) when Apache uses another port
  than 80.

## 1.9.4

A security release: please update.

### Security

- **Private files of projects are closed.** `.git` and other hidden folders,
  logs and database files (`.log`, `.sql`, `.sqlite`) could be opened through
  `http://localhost/<project>/`, and `.git` also on the project's own address
  when it is served from its main folder. With **Other devices** or **Share** on,
  others could reach them too. Of Laravel and similar projects,
  `http://localhost/` now opens only the public folder.
- **The server no longer runs as administrator by default.** PHP, and with it every
  site and Composer package, had full rights on the PC. This update switches the
  setting off once. Windows then asks when the hosts file changes; with
  **Wildcard DNS** on it asks only once.
- **Other users of the PC** can no longer change the program folder or read the
  keys of the HTTPS certificates. If you share the PC and have trusted the
  certificate, replace it (README, HTTPS). The programs themselves can be changed
  only by administrators.
- **Downloads are checked:** Apache and Adminer by SHA-256, MySQL by Oracle's
  signature. Nothing is installed when a check fails.

### Added

- An **Update all** button next to **Restart all** when two or more of Apache,
  PHP, MySQL, Mailpit and Redis have an update. It installs them one after
  another; when one fails, the others still continue.

## 1.9.3

### Added

- A **Support on Ko-fi** link in the footer. It opens your browser; the program
  itself stays free, with nothing locked.

## 1.9.2

### Changed

- The version is shown only in the title of the window, no longer next to the
  name inside it.
- A thin footer stays at the bottom of the window. It shows whether the services
  are running and has **Report a problem**, which was in the header.

## 1.9.1

### Added

- **Update buttons next to the versions** on the Overview tab for Apache, PHP,
  MySQL, Mailpit and Redis. When a new Apache, Mailpit or Redis does not start,
  the old one comes back.

### Changed

- The Overview tab shows the services as a compact list, one line each, instead
  of cards.
- The version is shown next to the name, in the window and on the taskbar.

### Fixed

- Saving a setting no longer fails with "Access is denied" when another program,
  such as an antivirus, reads the file at that moment.
- **Update now** waits for other work, such as a database update, instead of
  cutting it off.
- Downloads of Redis and Mailpit are checked against their SHA-256.

## 1.9.0

### Added

- **Update MySQL and MariaDB** from the Overview tab. Your data is copied to the
  `backups` folder first; if the new version does not start, the old one comes
  back with your data.

### Changed

- **Your sites are open to this PC only.** Until now other devices on the network
  could reach them, Adminer included, when Windows Firewall allowed it. To test
  on a phone, turn on **Settings → Other devices**.

## 1.8.0

### Added

- **Update now:** when a new version is out, one button downloads it, checks it,
  installs it and opens Omni Web Server again. Settings, projects and databases
  stay. It works from this version on; to get here, run the installer once more.

### Fixed

- The installer waits for a large database to close instead of a fixed 2.5 seconds.

## 1.7.0

### Added

- **Report a problem** in the window, next to failed tasks and in the tray menu.
  It opens the bug form on GitHub with your versions filled in; nothing is sent
  until you submit it there.

### Fixed

- An install address for a component that cannot use one is refused instead of ignored.

## 1.6.1

### Fixed

- Quitting from the tray icon or with `ows quit` now also closes the window.
  After a crash the window stays and offers to start the server again.
- MySQL and Redis are closed properly when Windows shuts down or you sign out.
  Until now Windows ended them in the middle of their work.
- MySQL is also closed properly when its root password was changed outside
  Omni Web Server.
- New installs get the current MySQL 8.4; since mysql.com stopped answering the
  version check they got 8.4.6.
- Starting again right after quitting waits for the old server instead of failing.

### Security

- MySQL's second port (33060) was open to the whole network; it is now limited to this PC.
- Built with a supported Go version. 1.6.0 was built with Go 1.22, which no
  longer gets security fixes.

### Added

- The first time you close the window, a notification says that the server keeps running.
- Releases carry a proof that GitHub built them from this repository:
  `gh attestation verify <file> --repo spasimirkirov/omni-web-server`.

## 1.6.0

- Desktop window instead of the dashboard in the browser.
- The local API needs a key that is new on every start.
- WordPress settings, Start with Windows, search in projects and logs, folder
  picker, drag and drop, and Windows notifications.
- The update check can be turned off in the installer.

Older versions: see the [releases](https://github.com/spasimirkirov/omni-web-server/releases).
