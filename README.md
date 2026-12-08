# FORKBOX

### WE NEED TUI
VPN client for Linux written in Go: a TUI, a CLI and a systemd daemon over one
Control API, with swappable cores on top.

![Status screen](docs/screenshots/status.png)

### Proxy and TUN modesHttp/Socks
- HTTP
- SOCKS
- TUN
### Customizable  layout
- Create your main menu

### SPEED SPEED SPEED 
- Round-robin balancing
- Fastest/failover/sticky strategies
### No more switching
- Flexible routing settings
- GeoIP downloadable in-app

### YES I SUPPORT SYSTEMD PROPAGANDA
- forkboxd running as a systemctl service
- forkbox and forkbox-cli as clients

## Installation

### Debian / Ubuntu

```sh
sudo apt install ./forkbox_<version>_amd64.deb
```

### Fedora

```sh
sudo dnf install ./forkbox-<version>-1.x86_64.rpm
```

### Arch Linux (AUR)

```sh
yay -S forkbox       # builds from source
yay -S forkbox-bin   # or the prebuilt package
```

### From source

```sh
make build
sudo make install
sudo usermod -aG forkbox "$USER"   # access to the control socket
sudo systemctl enable --now forkbox
```

Log out and back in after `usermod` so the new group applies.

## Quick start

```sh
forkbox                # the TUI
```

```sh
# the same through the CLI
forkbox-cli core install sing-box-lx
forkbox-cli subs add --url 'https://example/sub' --id work --refresh 24h --hwid auto
forkbox-cli profiles activate work
forkbox-cli apply
forkbox-cli up
```

## Documentation

- [Architecture and contracts](docs/architecture.md)
- [Third-party notices](THIRD_PARTY_NOTICES.md)

## License

MIT — see [LICENSE](LICENSE).

Copyright (c) 2026 FORKBOX contributors.