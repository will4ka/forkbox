# FORKBOX build/install. Static binaries (CGO disabled); the core is an
# external process and is never linked into the client.

GO         ?= go
VERSION    ?= $(shell git describe --tags --always 2>/dev/null || echo 0.1.0)
VERSION    := $(if $(strip $(VERSION)),$(VERSION),0.1.0)
# Package version: no leading v, and "v1.2-3-gabc" becomes "1.2.3.gabc" (the
# hyphen is reserved for the revision in deb and forbidden in rpm).
PKG_VERSION := $(shell echo '$(VERSION)' | sed -E 's/^v//; s/-([0-9]+)-g/\.\1.g/; s/-/./g')
# TARGET_OS/TARGET_ARCH: "GOARCH" is a built-in make variable, never name a
# variable that way.
TARGET_OS  ?= $(shell $(GO) env GOOS)
TARGET_ARCH ?= $(shell $(GO) env GOARCH)
RPMARCH    := $(if $(filter amd64,$(TARGET_ARCH)),x86_64,$(if $(filter arm64,$(TARGET_ARCH)),aarch64,$(TARGET_ARCH)))
BUILD_DIR  := build
DIST_DIR   := dist
NFPM       ?= v2.43.0 # builds deb/rpm/apk from contrib/packaging/nfpm.yaml
PREFIX     ?= /usr
DESTDIR    ?=
LDFLAGS    := -s -w -X forkbox/internal/version.Version=$(VERSION)
GOFILES    := $(shell find . -name '*.go' -not -path './vendor/*')

.PHONY: all build test race vet fmt-check install clean package package-deb package-rpm package-tarball

all: build

build:
	mkdir -p $(BUILD_DIR)
	GOOS=$(TARGET_OS) GOARCH=$(TARGET_ARCH) CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(BUILD_DIR)/forkboxd ./cmd/forkboxd
	GOOS=$(TARGET_OS) GOARCH=$(TARGET_ARCH) CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(BUILD_DIR)/forkbox-cli ./cmd/forkbox-cli
	GOOS=$(TARGET_OS) GOARCH=$(TARGET_ARCH) CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(BUILD_DIR)/forkbox ./cmd/forkbox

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
	install -Dm755 $(BUILD_DIR)/forkboxd $(DESTDIR)$(PREFIX)/bin/forkboxd
	install -Dm755 $(BUILD_DIR)/forkbox-cli $(DESTDIR)$(PREFIX)/bin/forkbox-cli
	install -Dm755 $(BUILD_DIR)/forkbox $(DESTDIR)$(PREFIX)/bin/forkbox
	install -Dm644 contrib/systemd/forkbox.service $(DESTDIR)$(PREFIX)/lib/systemd/system/forkbox.service
	install -Dm644 contrib/sysusers.d/forkbox.conf $(DESTDIR)$(PREFIX)/lib/sysusers.d/forkbox.conf
	install -Dm644 docs/architecture.md $(DESTDIR)$(PREFIX)/share/doc/forkbox/architecture.md
	install -Dm644 README.md $(DESTDIR)$(PREFIX)/share/doc/forkbox/README.md
	# Create the forkbox system group (access to the control socket); skipped for
	# staged installs, where the host must not be touched.
ifneq ($(DESTDIR),)
	@:
else
	-@systemd-sysusers $(PREFIX)/lib/sysusers.d/forkbox.conf
endif

clean:
	rm -rf $(BUILD_DIR) $(DIST_DIR) .nfpm-stage

# Release artifacts: .deb, .rpm and a plain tarball, see contrib/packaging/.
package: package-deb package-rpm package-tarball

define NFPM_PACKAGE
	mkdir -p $(DIST_DIR) .nfpm-stage
	install -m755 $(BUILD_DIR)/forkboxd $(BUILD_DIR)/forkbox-cli $(BUILD_DIR)/forkbox .nfpm-stage/
	FORKBOX_ARCH=$(TARGET_ARCH) FORKBOX_VERSION=$(PKG_VERSION) \
		$(GO) run github.com/goreleaser/nfpm/v2/cmd/nfpm@$(NFPM) package -f contrib/packaging/nfpm.yaml
endef

package-deb: build
	$(NFPM_PACKAGE) -p deb -t $(DIST_DIR)/forkbox_$(PKG_VERSION)_$(TARGET_ARCH).deb

package-rpm: build
	$(NFPM_PACKAGE) -p rpm -t $(DIST_DIR)/forkbox-$(PKG_VERSION)-1.$(RPMARCH).rpm

package-tarball: build
	mkdir -p $(DIST_DIR)/forkbox-$(PKG_VERSION)
	install -m755 $(BUILD_DIR)/forkboxd $(BUILD_DIR)/forkbox-cli $(BUILD_DIR)/forkbox $(DIST_DIR)/forkbox-$(PKG_VERSION)/
	install -m644 README.md LICENSE contrib/systemd/forkbox.service contrib/sysusers.d/forkbox.conf contrib/migrate-to-forkbox.sh $(DIST_DIR)/forkbox-$(PKG_VERSION)/
	tar -C $(DIST_DIR) -czf $(DIST_DIR)/forkbox_$(PKG_VERSION)_$(TARGET_OS)_$(TARGET_ARCH).tar.gz forkbox-$(PKG_VERSION)
	rm -rf $(DIST_DIR)/forkbox-$(PKG_VERSION)
