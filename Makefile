.PHONY: build engine reference install uninstall test clean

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

test:
	go test ./...

clean:
	rm -rf .build/engine .build/source .build/reference .build/reference-src .build/install.log .build/applied.patch dt
