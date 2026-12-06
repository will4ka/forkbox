# FORKLIENT build/install. Static binaries (CGO disabled); the core is an
# external process and is never linked into the client.

GO         ?= go
VERSION    ?= $(shell git describe --tags --always 2>/dev/null || echo 0.1.0)
VERSION    := $(if $(strip $(VERSION)),$(VERSION),0.1.0)
BUILD_DIR  := build
PREFIX     ?= /usr
DESTDIR    ?=
LDFLAGS    := -s -w -X forklient/internal/version.Version=$(VERSION)
GOFILES    := $(shell find . -name '*.go' -not -path './vendor/*')

.PHONY: all build test race vet fmt-check install clean

all: build

build:
	mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(BUILD_DIR)/lxboxd ./cmd/lxboxd
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(BUILD_DIR)/lxbox-cli ./cmd/lxbox-cli
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(BUILD_DIR)/lxbox ./cmd/lxbox

test:
	$(GO) test ./...

race:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

fmt-check:
	@out="$$(gofmt -l $(GOFILES))"; \
	if [ -n "$$out" ]; then \
		echo "gofmt required for:"; echo "$$out"; exit 1; \
	fi

install: build
	install -Dm755 $(BUILD_DIR)/lxboxd $(DESTDIR)$(PREFIX)/bin/lxboxd
	install -Dm755 $(BUILD_DIR)/lxbox-cli $(DESTDIR)$(PREFIX)/bin/lxbox-cli
	install -Dm755 $(BUILD_DIR)/lxbox $(DESTDIR)$(PREFIX)/bin/lxbox
	install -Dm644 contrib/systemd/lxbox.service $(DESTDIR)$(PREFIX)/lib/systemd/system/lxbox.service
	install -Dm644 contrib/sysusers.d/lxbox.conf $(DESTDIR)$(PREFIX)/lib/sysusers.d/lxbox.conf
	install -Dm644 docs/architecture.md $(DESTDIR)$(PREFIX)/share/doc/lxbox/architecture.md
	install -Dm644 README.md $(DESTDIR)$(PREFIX)/share/doc/lxbox/README.md
	# Create the lxbox system group (access to the control socket); skipped for
	# staged installs, where the host must not be touched.
ifneq ($(DESTDIR),)
	@:
else
	-@systemd-sysusers $(PREFIX)/lib/sysusers.d/lxbox.conf
endif

clean:
	rm -rf $(BUILD_DIR)
