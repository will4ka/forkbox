# FORKBOX

VPN TUI Client written in Go

<!--
TUI screenshots: drop them into docs/screenshots/ and reference them here.
![Status](docs/screenshots/status.png)
-->

## Features

<!-- What the client can do. Skeleton: -->

- Subscriptions and single nodes become a core configuration; traffic goes through a system TUN or local HTTP/SOCKS5 ports.
- Node groups with `fastest`, `round-robin`, `sticky` and `failover` balancing.
- Routing: presets, geo rules (GEOIP/GEOSITE), rule-sets.
- Swappable cores: `sing-box-lx`, `sing-box`, `hiddify-sing-box`, `Xray-core`, `mihomo`.
- TUI, CLI and a Control API on top of one daemon.

## Components

| Component     | What it is                                         |
|---------------|----------------------------------------------------|
| `forkboxd`    | systemd daemon, owns the state and the Control API |
| `forkbox-cli` | CLI for scripts and offline config generation      |
| `forkbox`     | TUI (Bubble Tea)                                   |

## Requirements

<!-- OS, kernel, privileges. Cores are downloaded separately and are not part of the package. -->

## Installation

<!-- Package repository or release; building from source is below. -->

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
# from source
paru -S forkbox
# prebuilt binaries from the latest release
paru -S forkbox-bin
```

### From source

```sh
make build
sudo make install
sudo usermod -aG forkbox "$USER"   # log out and back in for the group to apply
sudo systemctl enable --now forkbox
```

Upgrading from the old name (forklient): `sudo ./contrib/migrate-to-forkbox.sh`.

## Quick start

```sh
forkbox-cli core install sing-box-lx
forkbox-cli subs add --url 'https://example/sub' --id work --refresh 24h --hwid auto
forkbox-cli profiles activate work
forkbox-cli apply
forkbox-cli up
forkbox          # TUI
```

<!-- Full syntax: forkbox-cli --help -->

## Building from source

Go 1.27+ is required; CGO is not used.

```sh
make build        # build/forkboxd, build/forkbox-cli, build/forkbox
make test         # unit tests
make race         # tests with -race
make vet
make fmt-check
make package      # dist/: .deb, .rpm and a tarball for the current arch
```

`make package TARGET_ARCH=arm64` cross-compiles static binaries for another arch.

## Documentation

- [Architecture and contracts](docs/architecture.md)
- [Third-party notices](THIRD_PARTY_NOTICES.md)

<!-- How to add a core or a profile, how the Control API works: as needed. -->

## License

<!-- Which license (see LICENSE) and what it means for users. -->
