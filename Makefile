.PHONY: build engine reference install uninstall web test clean

build:
	go build -trimpath -ldflags="-s -w" -o dt .

engine:
	./scripts/dependencies
	./scripts/build-engine

reference:
	./scripts/dependencies
	./scripts/build-engine --reference

install: engine
	$(MAKE) build
	./scripts/install

uninstall:
	./scripts/uninstall

web:
	cd cmd/dt-web/ui && pnpm install --frozen-lockfile && pnpm build
	go build -trimpath -tags webui -o .build/dt-web ./cmd/dt-web

test:
	go test ./...

clean:
	rm -rf .build/dt-web cmd/dt-web/static/app .build/engine .build/source .build/reference .build/reference-src .build/install.log .build/applied.patch dt
