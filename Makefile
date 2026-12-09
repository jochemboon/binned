.PHONY: all apps host serve run test clean

all: apps host

apps:
	@mkdir -p dist/apps
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o dist/apps/home.elf    ./apps/home
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o dist/apps/todo.elf    ./apps/todo
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o dist/apps/3d.elf      ./apps/3d
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o dist/apps/classic.elf ./apps/classic
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o dist/apps/doom.elf    ./apps/doom
	./apps/quake3/build.sh
	./apps/voidworks/build.sh
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o dist/apps/paint.elf   ./apps/paint
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o dist/apps/life.elf    ./apps/life
	@ls -lh dist/apps/

host:
	@mkdir -p dist
	@if [ ! -f pkg/zygote/zygote.elf ] || [ pkg/zygote/src/zygote.c -nt pkg/zygote/zygote.elf ]; then \
		./third_party/toolchain/musl/bin/musl-gcc -static -Os -s -Wall -Wextra pkg/zygote/src/zygote.c -o pkg/zygote/zygote.elf; \
	fi
	go build -o dist/binserve ./cmd/binserve
	go build -o dist/binned   ./cmd/binbrowse

serve: apps host
	./dist/binserve -addr 127.0.0.1:8080 -apps dist/apps

run: all
	./run.sh

test: all
	@bash -c ' \
		./dist/binserve -addr 127.0.0.1:18080 -apps dist/apps & \
		PID=$$!; \
		trap "kill $$PID 2>/dev/null || true" EXIT; \
		sleep 0.4; \
		./dist/binned --headless-test --url http://127.0.0.1:18080/ --shots dist/shots \
	'

clean:
	rm -rf dist /tmp/binbrowse-cache
