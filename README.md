# stoke

A terminal UI that starts what a Laravel app needs while you develop, and
lets you stop it when you are done — so MySQL and friends do not have to run
as always-on services.

Run `stoke` anywhere inside a Laravel project (a directory with `artisan`, or
below one). It reads `.env`, `composer.json` and `package.json`, then:

- starts the Homebrew services the app points at: MySQL / MariaDB /
  PostgreSQL from `DB_CONNECTION`, Redis (or Valkey) when a driver uses
  `redis`, Memcached, Meilisearch, Mailpit — only when the host is local;
- starts `queue:listen` (or Horizon), `schedule:work`, Vite (`<pm> run dev`),
  and Reverb when broadcasting uses it. `pail` and `serve` are listed but
  start only on request;
- shows each item's log and memory use (resident size of its process tree).

stoke never changes whether a Homebrew service starts at login, which is
recorded by its plist in `~/Library/LaunchAgents`.

- To start a service, it uses `brew services run`, which does not register
  it, so it stays off after a reboot. A registered service is started with
  `brew services start`, which keeps it registered, and one still loaded in
  launchd (stopped by `brew services kill` elsewhere) with
  `launchctl kickstart`.
- To stop a service, it uses `launchctl bootout`, which unloads the job but
  leaves the plist alone. `brew services stop` would also delete the plist,
  and `brew services kill` cannot stop services launchd keeps alive, such as
  php and mysql.

On quit, stoke stops its processes but leaves Homebrew services running; stop
them from stoke when you no longer need them. Every other Homebrew service is
listed under "Other services", so you can start or stop it from here.

## Keys

| Key | Action |
| --- | --- |
| `↑` `↓` / `k` `j` | select |
| `space` / `enter` | start or stop |
| `r` | restart a process |
| `a` | start everything the project needs |
| `x` | stop all processes |
| `c` | clear the log shown in stoke |
| `D` `D` | empty a service's log files (press twice to confirm) |
| `pgup` `pgdn` / `g` `G` | scroll the log |
| `q` | quit and clean up |

`stoke -n` opens without starting anything.

## Configuration

Optional. `~/.config/stoke/config.json` is read first, then `.stoke.json` in
the project.

```json
{
  "formulas": { "mysql": "mysql@8.4" },
  "services": ["mailpit"],
  "processes": [
    { "name": "ssr", "command": "php artisan inertia:start-ssr", "autostart": true }
  ],
  "disable": ["serve"]
}
```

- `formulas`: which Homebrew formula to use for a service family. Without it,
  stoke picks a running one, else the newest installed version.
- `services`: extra formulas to start.
- `processes`: extra commands; one with a default's name replaces it.
- `disable`: default processes to hide.

## Build

Requires Go and Homebrew (macOS).

```sh
./build.sh            # build/stoke
./build.sh --install  # also copies it to ~/.local/bin
```

## License

MIT
