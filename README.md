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

stoke never changes whether a Homebrew service starts at login. It starts
services with `brew services run`, which does not register them, so they stay
off after a reboot. A service that is already registered is started with
`brew services start`, which keeps it registered, and one that is still
loaded in launchd after `brew services kill` with `launchctl kickstart`,
because launchd refuses to load it again. To stop one, it uses `brew services stop` only when the
service is not registered (there is nothing to unregister), and
`brew services kill` when it is, which keeps the registration. Homebrew
refuses to kill a registered service that it restarts automatically; stoke
then shows the error and leaves it running.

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
| `c` | clear the log |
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
