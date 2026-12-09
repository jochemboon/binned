.PHONY: all apps apps-go apps-target apps-multiarch host serve run test clean

GO_APPS := home todo 3d classic doom paint life
TARGET_OS ?= linux
TARGET_ARCH ?= amd64
HOST_OS := $(shell go env GOOS)
EXE_EXT := $(if $(filter windows,$(HOST_OS)),.exe,)

# Map Go GOARCH to canonical Binned arch directory name (amd64->x86_64, arm64->aarch64, loong64->loongarch64).
CANON_ARCH = $(if $(filter amd64,$(1)),x86_64,$(if $(filter arm64,$(1)),aarch64,$(if $(filter loong64,$(1)),loongarch64,$(1))))

all: apps host

# Build default apps (all Go apps + optional C/Rust apps when third_party toolchains exist).
apps: apps-go
	@if [ -x ./third_party/toolchain/musl/bin/musl-gcc ] && [ -f ./third_party/q3demo/pak0.pk3 ]; then \
		./apps/quake3/build.sh; \
	fi
	@if [ -x ./third_party/toolchain/musl/bin/musl-gcc ] && [ -d ./third_party/voidworks ]; then \
		./apps/voidworks/build.sh; \
	fi
	@ls -lh dist/apps/

apps-go:
	@mkdir -p dist/apps
	@for app in $(GO_APPS); do \
		CGO_ENABLED=0 GOOS=$(TARGET_OS) GOARCH=$(TARGET_ARCH) go build -ldflags="-s -w" -o dist/apps/$$app.elf ./apps/$$app || exit 1; \
	done

# Build all pure-Go apps for one specific TARGET_OS/TARGET_ARCH into dist/apps/<os>/<arch>/.
apps-target:
	@out="dist/apps/$(TARGET_OS)/$(call CANON_ARCH,$(TARGET_ARCH))"; \
	mkdir -p "$$out"; \
	for app in $(GO_APPS); do \
		echo "  build $$out/$$app.elf ($(TARGET_OS)/$(TARGET_ARCH))"; \
		CGO_ENABLED=0 GOOS=$(TARGET_OS) GOARCH=$(TARGET_ARCH) go build -ldflags="-s -w" -o "$$out/$$app.elf" ./apps/$$app || exit 1; \
	done

# Cross-compile all pure-Go ELF web apps across multiple guest OSes and CPU architectures.
MULTIARCH_TARGETS ?= linux/amd64 linux/arm64 linux/riscv64 linux/ppc64le freebsd/amd64 freebsd/arm64 netbsd/amd64 openbsd/amd64
apps-multiarch:
	@for t in $(MULTIARCH_TARGETS); do \
		os="$${t%/*}"; arch="$${t#*/}"; \
		$(MAKE) --no-print-directory apps-target TARGET_OS="$$os" TARGET_ARCH="$$arch" || exit 1; \
	done

host:
	@mkdir -p dist
	@if [ "$(HOST_OS)" = "linux" ] && [ "$$(go env GOARCH)" = "amd64" ] && [ -x ./third_party/toolchain/musl/bin/musl-gcc ]; then \
		if [ ! -f pkg/zygote/zygote.elf ] || [ pkg/zygote/src/zygote.c -nt pkg/zygote/zygote.elf ]; then \
			./third_party/toolchain/musl/bin/musl-gcc -static -Os -s -Wall -Wextra pkg/zygote/src/zygote.c -o pkg/zygote/zygote.elf; \
		fi; \
	fi
	go build -o dist/binserve$(EXE_EXT) ./cmd/binserve
	go build -o dist/binned$(EXE_EXT)   ./cmd/binbrowse

serve: apps host
	./dist/binserve$(EXE_EXT) -addr 127.0.0.1:8080 -apps dist/apps

run: all
	./run.sh

test: all
	@bash -c ' \
		./dist/binserve$(EXE_EXT) -addr 127.0.0.1:18080 -apps dist/apps & \
		PID=$$!; \
		trap "kill $$PID 2>/dev/null || true" EXIT; \
		sleep 0.4; \
		./dist/binned$(EXE_EXT) --headless-test --url http://127.0.0.1:18080/ --shots dist/shots \
	'

clean:
	rm -rf dist /tmp/binbrowse-cache
